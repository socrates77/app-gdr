// Comando gdr: unico binario, con modalità --host e --join.
//
//	gdr --host :7777                                   server + UI del master
//	gdr --join 192.168.1.10:7777 --fp <impronta> --name Alice
//	gdr "gdr://join?addr=…&fp=…&ticket=…"            invito (anche dal clic sul link)
//	gdr --register-scheme                             registra i link gdr:// (Windows, Linux)
//	gdr --discord-setup                               configura il bot Discord
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gdr/internal/client"
	"gdr/internal/netutil"
	"gdr/internal/server"
	"gdr/internal/ui"
)

const defaultGMName = "Master"

type options struct {
	host     string // indirizzo di ascolto, es. ":7777"
	join     string // indirizzo dell'host, es. "192.168.1.10:7777"
	fp       string // impronta del certificato dell'host (pinning)
	name     string
	noUI     bool
	noUPnP   bool   // non aprire la porta sul router
	public   string // indirizzo pubblico indicato a mano (port forwarding), es. gioco.example:7777
	devNames bool   // l'host ammette i giocatori col solo nome (sviluppo)
	devInv   bool   // l'host crea inviti per i nomi scritti nel terminale (sviluppo)
	logLevel slog.Level
	version  bool // stampa la versione ed esce

	link       *netutil.JoinLink // invito gdr:// passato come argomento
	register   bool              // registra lo schema gdr:// ed esce
	unregister bool              // toglie la registrazione ed esce
	discordSet bool              // configura il bot Discord ed esce
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "gdr:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	opts, err := parseFlags(args, os.Stderr)
	if err != nil {
		return err
	}
	if opts.version {
		fmt.Println("gdr", version)
		return nil
	}
	if opts.register || opts.unregister {
		exe, err := executablePath()
		if err != nil {
			return err
		}
		if opts.unregister {
			if err := unregisterScheme(); err != nil {
				return err
			}
			fmt.Println("link gdr:// non più associati a gdr")
			return nil
		}
		if err := registerScheme(exe); err != nil {
			return err
		}
		fmt.Println("link gdr:// associati a", exe)
		return nil
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: opts.logLevel}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if opts.discordSet {
		return runDiscordSetup(ctx, os.Stderr)
	}

	if opts.host != "" {
		return runHost(ctx, opts, log)
	}
	return runJoin(ctx, opts, log)
}

func parseFlags(args []string, out io.Writer) (options, error) {
	var opts options
	var level string
	fs := flag.NewFlagSet("gdr", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&opts.host, "host", "", "avvia l'host in ascolto su `indirizzo` (es. :7777)")
	fs.StringVar(&opts.join, "join", "", "collegati all'host `host:porta` (es. 192.168.1.10:7777)")
	fs.StringVar(&opts.fp, "fp", "", "con --join: `impronta` del certificato dell'host, stampata all'avvio dell'host")
	fs.StringVar(&opts.name, "name", "", "nome del giocatore (con --host: nome del master)")
	fs.BoolVar(&opts.devNames, "dev-name-join", false, "con --host: ammette i giocatori col solo nome, senza invito (solo per sviluppo e prove in LAN: chiunque raggiunga l'host può prendere il posto di un altro)")
	fs.BoolVar(&opts.devInv, "dev-invites", false, "con --host: scrivi nel terminale il nome di un giocatore e ricevi il suo link d'invito (prove senza Discord)")
	fs.BoolVar(&opts.noUPnP, "no-upnp", false, "con --host: non aprire la porta sul router con UPnP")
	fs.StringVar(&opts.public, "public", "", "con --host: `host:porta` pubblico da mettere negli inviti, se hai aperto la porta a mano sul router (anche un nome DNS)")
	fs.BoolVar(&opts.noUI, "no-ui", false, "con --host: solo server, senza finestra del master")
	fs.StringVar(&level, "log", "info", "livello di log: debug, info, warn, error")
	fs.BoolVar(&opts.version, "version", false, "stampa la versione ed esce")
	fs.BoolVar(&opts.register, "register-scheme", false, "associa i link gdr:// a questo eseguibile (Windows, Linux) ed esce")
	fs.BoolVar(&opts.discordSet, "discord-setup", false, "configura il bot Discord (token, server, canale, master) ed esce; guida in docs/DISCORD.md")
	fs.BoolVar(&opts.unregister, "unregister-scheme", false, "toglie l'associazione dei link gdr:// ed esce")
	fs.Usage = func() {
		fmt.Fprintln(out, "Uso:\n  gdr --host :7777 [--name Master] [--no-ui] [--public host:porta] [--no-upnp] [--dev-name-join]\n  gdr \"gdr://join?…\"   (invito ricevuto da Discord)\n  gdr --join host:porta --fp impronta --name Alice\n  gdr --register-scheme | --unregister-scheme\n  gdr --version\n\nOpzioni:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if err := opts.logLevel.UnmarshalText([]byte(level)); err != nil {
		return options{}, fmt.Errorf("--log: %w", err)
	}
	if opts.version {
		if fs.NArg() > 0 {
			return options{}, fmt.Errorf("argomenti inattesi: %v", fs.Args())
		}
		return opts, nil
	}
	if fs.NArg() == 1 && netutil.IsJoinLink(fs.Arg(0)) {
		// L'errore di ParseJoinLink non contiene il link (c'è il ticket).
		l, err := netutil.ParseJoinLink(fs.Arg(0))
		if err != nil {
			return options{}, err
		}
		if opts.host != "" || opts.join != "" || opts.name != "" || opts.fp != "" ||
			opts.noUI || opts.devNames || opts.devInv || opts.noUPnP || opts.public != "" ||
			opts.register || opts.unregister || opts.discordSet {
			return options{}, errors.New("con un link gdr:// si può usare solo --log")
		}
		opts.link = &l
		return opts, nil
	}
	if fs.NArg() > 0 {
		return options{}, fmt.Errorf("argomenti inattesi: %v", fs.Args())
	}
	if opts.discordSet {
		if opts.host != "" || opts.join != "" || opts.register || opts.unregister {
			return options{}, errors.New("--discord-setup va da solo")
		}
		return opts, nil
	}
	if opts.register || opts.unregister {
		if opts.register && opts.unregister {
			return options{}, errors.New("usa --register-scheme oppure --unregister-scheme")
		}
		if opts.host != "" || opts.join != "" {
			return options{}, errors.New("--register-scheme e --unregister-scheme vanno da soli")
		}
		return opts, nil
	}
	switch {
	case opts.host != "" && opts.join != "":
		return options{}, errors.New("usa --host oppure --join, non entrambi")
	case opts.host == "" && opts.join == "":
		fs.Usage()
		return options{}, errors.New("serve --host, --join o un link gdr://")
	case opts.join != "" && strings.TrimSpace(opts.name) == "":
		return options{}, errors.New("con --join serve --name")
	case opts.join != "" && opts.fp == "":
		return options{}, errors.New("con --join serve --fp (l'impronta che l'host stampa all'avvio)")
	case opts.host != "" && opts.fp != "":
		return options{}, errors.New("--fp vale solo con --join")
	case opts.join != "" && (opts.noUPnP || opts.public != ""):
		return options{}, errors.New("--no-upnp e --public valgono solo con --host")
	case opts.join != "" && (opts.devNames || opts.devInv):
		return options{}, errors.New("--dev-name-join e --dev-invites valgono solo con --host")
	case opts.join != "" && opts.noUI:
		return options{}, errors.New("--no-ui vale solo con --host")
	}
	if opts.host != "" && opts.name == "" {
		opts.name = defaultGMName
	}
	if opts.host != "" {
		if _, _, err := net.SplitHostPort(opts.host); err != nil {
			return options{}, fmt.Errorf("--host %q: %w", opts.host, err)
		}
	}
	if opts.public != "" {
		h, p, err := net.SplitHostPort(opts.public)
		if err != nil || h == "" || p == "" {
			return options{}, fmt.Errorf("--public %q: atteso host:porta", opts.public)
		}
	}
	if opts.join != "" {
		if _, err := client.URLFromAddr(opts.join); err != nil {
			return options{}, fmt.Errorf("--join: %w", err)
		}
		if _, err := netutil.ParseFingerprint(opts.fp); err != nil {
			return options{}, fmt.Errorf("--fp: %w", err)
		}
	}
	return opts, nil
}

func runHost(ctx context.Context, opts options, log *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	w, spawn, err := demoWorld()
	if err != nil {
		return err
	}
	gmKey, err := server.NewGMKey()
	if err != nil {
		return err
	}
	srv, err := server.New(server.Config{World: w, GMKey: gmKey, Spawn: spawn, Logger: log,
		AllowNameJoin: opts.devNames})
	if err != nil {
		return err
	}

	// Certificato di sessione: nuovo a ogni avvio, i giocatori ne
	// verificano l'impronta.
	cert, err := netutil.NewSessionCert(time.Now())
	if err != nil {
		return err
	}

	var lc net.ListenConfig
	tcp, err := lc.Listen(ctx, "tcp", opts.host)
	if err != nil {
		return fmt.Errorf("ascolto su %s: %w", opts.host, err)
	}
	ln := tls.NewListener(tcp, cert.ServerConfig())
	mux := http.NewServeMux()
	mux.Handle("/ws", srv)
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = srv.Run(ctx)
	}()
	serveErr := make(chan error, 1)
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			cancel()
		}
	}()
	defer func() {
		cancel()
		sctx, scancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer scancel()
		_ = hs.Shutdown(sctx)
		<-runDone
	}()

	port := tcp.Addr().(*net.TCPAddr).Port
	// L'impronta non è un segreto (identifica il certificato, non dà
	// accesso): si può scrivere nel log e mandare ai giocatori.
	log.Info("host avviato", "versione", version, "ascolto", tcp.Addr().String(), "impronta", cert.Fingerprint)
	if opts.devNames {
		log.Warn("ingresso col solo nome attivo: chiunque raggiunga l'host può entrare al posto di un altro")
	}
	// Indirizzi per gli inviti e porta sul router, in background: la
	// finestra del master non aspetta il router.
	var addrs hostAddrs
	exposeDone := make(chan struct{})
	go func() {
		defer close(exposeDone)
		exposeHost(ctx, opts, port, &addrs, func(a []string) {
			printJoinInfo(os.Stderr, opts.devNames, cert.Fingerprint, a)
		}, log)
	}()
	defer func() {
		cancel()
		<-exposeDone // la porta sul router si richiude prima di uscire
	}()

	// Inviti: dal bot Discord o, per le prove, dal terminale. In
	// background, così la finestra del master non aspetta Discord.
	invitesDone := make(chan struct{})
	go func() {
		defer close(invitesDone)
		runInvites(ctx, opts, inviteFunc(srv, cert.Fingerprint, &addrs), log)
	}()
	defer func() {
		cancel()
		<-invitesDone // il bot chiude la sessione su Discord prima di uscire
	}()

	if opts.noUI {
		select {
		case <-ctx.Done():
		case err := <-serveErr:
			return fmt.Errorf("server http: %w", err)
		}
		return nil
	}

	// La UI del master è un client come gli altri: passa dalla rete locale.
	url, err := client.URLFromAddr(net.JoinHostPort(localDialHost(opts.host), fmt.Sprint(port)))
	if err != nil {
		return err
	}
	gm, err := client.New(client.Config{URL: url, Fingerprint: cert.Fingerprint, Name: opts.name, GMKey: gmKey, Logger: log})
	if err != nil {
		return err
	}
	clientErr := runClient(ctx, cancel, gm)
	if err := ui.Run(ctx, gm, opts.name, "GdR – host (GM)"); err != nil {
		return err
	}
	cancel()
	select {
	case err := <-serveErr:
		return fmt.Errorf("server http: %w", err)
	default:
	}
	return <-clientErr
}

func runJoin(ctx context.Context, opts options, log *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cfg, title, err := joinConfig(opts, log)
	if err != nil {
		return err
	}
	c, err := client.New(cfg)
	if err != nil {
		return err
	}
	clientErr := runClient(ctx, cancel, c)
	if err := ui.Run(ctx, c, opts.name, title); err != nil {
		return err
	}
	cancel()
	return <-clientErr
}

// joinConfig prepara la configurazione del client da un invito gdr:// o da
// --join/--fp/--name, con il titolo della finestra.
func joinConfig(opts options, log *slog.Logger) (client.Config, string, error) {
	cfg := client.Config{Logger: log}
	if l := opts.link; l != nil {
		for _, a := range l.Addrs {
			u, err := client.URLFromAddr(a)
			if err != nil {
				return client.Config{}, "", err
			}
			cfg.URLs = append(cfg.URLs, u)
		}
		cfg.Fingerprint, cfg.Ticket = l.Fingerprint, l.Ticket
		// Il link contiene il ticket: nel log solo gli indirizzi.
		log.Info("collegamento all'host da invito", "versione", version, "indirizzi", l.Addrs)
		return cfg, "GdR", nil
	}
	u, err := client.URLFromAddr(opts.join)
	if err != nil {
		return client.Config{}, "", err
	}
	cfg.URL, cfg.Fingerprint, cfg.Name = u, opts.fp, opts.name
	log.Info("collegamento all'host", "versione", version, "addr", opts.join, "name", opts.name)
	return cfg, "GdR – " + opts.name, nil
}

// runClient avvia il client in background. Se l'host rifiuta l'ingresso in
// modo definitivo annulla ctx (e quindi chiude la finestra).
func runClient(ctx context.Context, cancel context.CancelFunc, c *client.Client) <-chan error {
	errc := make(chan error, 1)
	go func() {
		err := c.Run(ctx)
		if err != nil {
			cancel()
		}
		errc <- err
	}()
	return errc
}

// localDialHost sceglie l'host a cui si collega la UI del master: lo stesso
// indirizzo di ascolto, oppure il loopback se si ascolta su tutte le
// interfacce.
func localDialHost(listen string) string {
	h, _, err := net.SplitHostPort(listen)
	if err != nil || h == "" || h == "0.0.0.0" || h == "::" {
		return "127.0.0.1"
	}
	return h
}
