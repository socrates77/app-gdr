package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/bwmarrin/discordgo"
	"golang.org/x/term"

	"gdr/internal/bridge"
	"gdr/internal/bridge/discordbot"
)

// runInvites fa entrare i giocatori finché ctx non viene annullato: dal
// terminale con --dev-invites, altrimenti con il bot Discord, se è
// configurato. Senza bot l'host resta utilizzabile (in LAN con
// --dev-name-join).
func runInvites(ctx context.Context, opts options, invite bridge.InviteFunc, log *slog.Logger) {
	cfg := bridge.SessionConfig{Title: "GdR di " + opts.name}
	if opts.devInv {
		if err := bridge.Run(ctx, bridge.NewConsole(os.Stdin, os.Stderr), cfg, invite, log); err != nil {
			log.Error("inviti dal terminale", "err", err)
		}
		return
	}
	bot, err := openBot(log)
	if err != nil {
		if errors.Is(err, discordbot.ErrNotConfigured) {
			log.Info("bot Discord non configurato: per gli inviti lancia gdr --discord-setup (guida in docs/DISCORD.md); per le prove usa --dev-invites")
		} else {
			log.Warn("bot Discord non avviato: i giocatori non possono entrare con Unisciti", "err", err)
		}
		return
	}
	defer func() {
		if err := bot.Disconnect(); err != nil {
			log.Warn("chiusura del bot Discord", "err", err)
		}
	}()
	log.Info("bot Discord collegato: la sessione è pubblicata nel canale")
	if err := bridge.Run(ctx, bot, cfg, invite, log); err != nil {
		log.Warn("bot Discord", "err", err)
	}
}

// openBot carica configurazione e token e si collega a Discord. La
// configurazione si legge per prima, così chi non usa il bot non tocca il
// portachiavi.
func openBot(log *slog.Logger) (*discordbot.Bot, error) {
	path, err := discordbot.DefaultConfigPath()
	if err != nil {
		return nil, err
	}
	if _, err := discordbot.LoadConfig(path); err != nil {
		return nil, err
	}
	token, err := discordbot.LoadToken()
	if err != nil {
		return nil, err
	}
	return discordbot.Open(token, path, log)
}

// --- gdr --discord-setup ---

// setupAPI è la parte dell'API Discord usata per controllare la
// configurazione; i test ne usano una finta.
type setupAPI interface {
	User(userID string, options ...discordgo.RequestOption) (*discordgo.User, error)
	Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	GuildMember(guildID, userID string, options ...discordgo.RequestOption) (*discordgo.Member, error)
}

// runDiscordSetup chiede token e ID, li controlla con Discord e li salva:
// il token nel portachiavi, il resto in discord.json. I giocatori già
// approvati restano.
func runDiscordSetup(ctx context.Context, out io.Writer) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("--discord-setup va lanciato da un terminale")
	}
	path, err := discordbot.DefaultConfigPath()
	if err != nil {
		return err
	}
	old, err := discordbot.LoadConfig(path)
	switch {
	case errors.Is(err, discordbot.ErrNotConfigured):
		old = nil
	case err != nil:
		return err
	}
	oldToken, err := discordbot.LoadToken()
	if err != nil && !errors.Is(err, discordbot.ErrNotConfigured) {
		return err
	}

	fmt.Fprintln(out, "Configurazione del bot Discord (guida: docs/DISCORD.md).")
	if oldToken != "" {
		fmt.Fprint(out, "Token del bot (non si vede mentre lo incolli; Invio per tenere quello salvato): ")
	} else {
		fmt.Fprint(out, "Token del bot (non si vede mentre lo incolli): ")
	}
	raw, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return fmt.Errorf("lettura del token: %w", err)
	}
	token := oldToken
	if strings.TrimSpace(string(raw)) != "" || oldToken == "" {
		if token, err = discordbot.CleanToken(string(raw)); err != nil {
			return err
		}
	}

	cfg, err := askIDs(bufio.NewReader(os.Stdin), out, old)
	if err != nil {
		return err
	}
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		return fmt.Errorf("discord: %w", err)
	}
	summary, err := verifySetup(ctx, s, cfg)
	if err != nil {
		return err
	}
	if token != oldToken {
		if err := discordbot.SaveToken(token); err != nil {
			return err
		}
	}
	if err := discordbot.SaveConfig(path, cfg); err != nil {
		return err
	}
	fmt.Fprintln(out, summary)
	fmt.Fprintf(out, "Configurazione salvata in %s; il token è nel portachiavi del sistema.\n", path)
	return nil
}

// askIDs chiede server, canale e master; Invio tiene il valore salvato.
func askIDs(r *bufio.Reader, out io.Writer, old *discordbot.Config) (*discordbot.Config, error) {
	cfg := &discordbot.Config{}
	if old != nil {
		*cfg = *old
	}
	for _, q := range []struct {
		prompt string
		v      *string
	}{
		{"ID del server", &cfg.GuildID},
		{"ID del canale di testo della sessione", &cfg.ChannelID},
		{"Il tuo ID utente (master)", &cfg.MasterID},
	} {
		for {
			if *q.v != "" {
				fmt.Fprintf(out, "%s [%s]: ", q.prompt, *q.v)
			} else {
				fmt.Fprintf(out, "%s: ", q.prompt)
			}
			line, err := r.ReadString('\n')
			if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
				return nil, fmt.Errorf("lettura: %w", err)
			}
			if s := strings.TrimSpace(line); s != "" {
				*q.v = s
			}
			if discordbot.IsSnowflake(*q.v) {
				break
			}
			if errors.Is(err, io.EOF) {
				return nil, errors.New("configurazione interrotta")
			}
			fmt.Fprintln(out, "  serve un numero: in Discord attiva la Modalità sviluppatore e usa \"Copia ID\"")
			*q.v = ""
		}
	}
	return cfg, nil
}

// verifySetup controlla con Discord che il token valga, che il canale sia
// un canale di testo del server e che il master ne sia membro. Restituisce
// un riassunto da mostrare.
func verifySetup(ctx context.Context, api setupAPI, cfg *discordbot.Config) (string, error) {
	opt := discordgo.WithContext(ctx)
	me, err := api.User("@me", opt)
	if err != nil {
		return "", fmt.Errorf("token rifiutato da Discord: %w", setupErr(err))
	}
	ch, err := api.Channel(cfg.ChannelID, opt)
	if err != nil {
		return "", fmt.Errorf("il bot non vede il canale (è nel server? ha View Channels?): %w", setupErr(err))
	}
	if ch.GuildID != cfg.GuildID {
		return "", errors.New("il canale non è in quel server")
	}
	if ch.Type != discordgo.ChannelTypeGuildText {
		return "", errors.New("serve un canale di testo")
	}
	m, err := api.GuildMember(cfg.GuildID, cfg.MasterID, opt)
	if err != nil {
		return "", fmt.Errorf("il master non risulta nel server: %w", setupErr(err))
	}
	master := m.Nick
	if master == "" && m.User != nil {
		master = m.User.Username
	}
	return fmt.Sprintf("Bot %s pronto: sessioni in #%s, master %s.", me.Username, ch.Name, master), nil
}

// setupErr toglie dagli errori di rete l'URL della richiesta.
func setupErr(err error) error {
	var re *discordgo.RESTError
	if errors.As(err, &re) && re.Response != nil {
		if re.Message != nil && re.Message.Message != "" {
			return fmt.Errorf("HTTP %s: %s", re.Response.Status, re.Message.Message)
		}
		return fmt.Errorf("HTTP %s", re.Response.Status)
	}
	return err
}
