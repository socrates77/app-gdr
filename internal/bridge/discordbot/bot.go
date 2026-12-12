package discordbot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"gdr/internal/bridge"
)

// Valori del bot.
const (
	idPrefix     = "gdr"
	actJoin      = "join"
	actApprove   = "ok"
	actDeny      = "no"
	joinCooldown = 10 * time.Second // tra due richieste dello stesso utente
	maxQueued    = 32               // richieste in attesa di un invito
	maxEvents    = 64               // interazioni in attesa del loop
	maxContent   = 2000             // limite di Discord per un messaggio
	maxChanName  = 100
)

// api è la parte di *discordgo.Session che usa il bot; i test ne usano una
// finta.
type api interface {
	Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	GuildChannelCreateComplex(guildID string, data discordgo.GuildChannelCreateData, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	ChannelDelete(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageEditComplex(m *discordgo.MessageEdit, options ...discordgo.RequestOption) (*discordgo.Message, error)
	InteractionRespond(i *discordgo.Interaction, resp *discordgo.InteractionResponse, options ...discordgo.RequestOption) error
	InteractionResponseEdit(i *discordgo.Interaction, e *discordgo.WebhookEdit, options ...discordgo.RequestOption) (*discordgo.Message, error)
}

// Bot è il Bridge verso Discord.
//
// Le interazioni (clic sui bottoni) arrivano dal gateway e passano da un
// canale al loop avviato da CreateSession, che possiede la lista dei
// giocatori e lo stato delle richieste. SendTicket e Refuse non toccano
// quello stato: rispondono all'interazione indicata in JoinRequest.Ref.
type Bot struct {
	api  api
	save func(*Config) error
	log  *slog.Logger
	now  func() time.Time

	events  chan *discordgo.Interaction
	invites chan bridge.JoinRequest

	// Scritti da CreateSession prima di avviare il loop, poi solo letti.
	cfg     *Config // Players lo cambia solo il loop
	tag     string  // distingue i bottoni di questa sessione da quelli vecchi
	msgID   string
	voiceID string

	gateway *discordgo.Session // nil nei test

	// Stato del loop.
	pending  map[string]string    // utente in attesa di approvazione → nome
	refused  map[string]bool      // rifiutati in questa sessione
	lastJoin map[string]time.Time // ultima richiesta di ciascun utente
}

func newBot(a api, cfg *Config, save func(*Config) error, log *slog.Logger) *Bot {
	if cfg.Players == nil {
		cfg.Players = make(map[string]Player)
	}
	return &Bot{
		api: a, cfg: cfg, save: save, log: log, now: time.Now,
		events:   make(chan *discordgo.Interaction, maxEvents),
		invites:  make(chan bridge.JoinRequest, maxQueued),
		pending:  make(map[string]string),
		refused:  make(map[string]bool),
		lastJoin: make(map[string]time.Time),
	}
}

// Open si collega a Discord con il token del bot e la configurazione in
// cfgPath. Il bot va chiuso con Disconnect.
func Open(token, cfgPath string, log *slog.Logger) (*Bot, error) {
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return nil, err
	}
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, fmt.Errorf("discord: %w", cleanErr(err))
	}
	// Bastano gli eventi del server (che portano le interazioni): nessun
	// intent privilegiato.
	s.Identify.Intents = discordgo.IntentsGuilds
	s.LogLevel = discordgo.LogError
	b := newBot(s, cfg, func(c *Config) error { return SaveConfig(cfgPath, c) }, log)
	b.gateway = s
	s.AddHandler(func(_ *discordgo.Session, ic *discordgo.InteractionCreate) { b.receive(ic.Interaction) })
	if err := s.Open(); err != nil {
		return nil, fmt.Errorf("collegamento a Discord: %w", cleanErr(err))
	}
	return b, nil
}

// Disconnect chiude il collegamento con Discord.
func (b *Bot) Disconnect() error {
	if b.gateway == nil {
		return nil
	}
	if err := b.gateway.Close(); err != nil {
		return fmt.Errorf("discord: %w", cleanErr(err))
	}
	return nil
}

// receive passa un'interazione al loop senza bloccare il gateway.
func (b *Bot) receive(i *discordgo.Interaction) {
	if i == nil || i.Type != discordgo.InteractionMessageComponent {
		return
	}
	select {
	case b.events <- i:
	default:
		b.log.Warn("troppi clic insieme: uno è stato scartato")
	}
}

// CreateSession crea il canale vocale (accanto al canale di testo) e
// pubblica il messaggio con il bottone Unisciti. Se il canale vocale non si
// può creare la sessione parte lo stesso, senza voce.
func (b *Bot) CreateSession(ctx context.Context, cfg bridge.SessionConfig) (bridge.Session, error) {
	tag, err := newTag()
	if err != nil {
		return bridge.Session{}, err
	}
	opt := discordgo.WithContext(ctx)
	ch, err := b.api.Channel(b.cfg.ChannelID, opt)
	if err != nil {
		return bridge.Session{}, fmt.Errorf("canale della sessione: %w", cleanErr(err))
	}
	if ch.GuildID != b.cfg.GuildID {
		return bridge.Session{}, errors.New("il canale della sessione non è nel server configurato")
	}
	title := strings.TrimSpace(cfg.Title)
	if title == "" {
		title = "GdR"
	}
	voice, err := b.api.GuildChannelCreateComplex(b.cfg.GuildID, discordgo.GuildChannelCreateData{
		Name:     truncate("🎲 "+title, maxChanName),
		Type:     discordgo.ChannelTypeGuildVoice,
		ParentID: ch.ParentID,
	}, opt)
	if err != nil {
		b.log.Warn("canale vocale non creato: si gioca senza (serve il permesso Gestisci canali)", "err", cleanErr(err))
		voice = nil
	}
	text := fmt.Sprintf("🎲 **Sessione aperta: %s**\nPremi **Unisciti** per ricevere il tuo invito.", escapeMarkdown(title))
	if voice != nil {
		text += fmt.Sprintf("\nCanale vocale: <#%s>", voice.ID)
	}
	msg, err := b.api.ChannelMessageSendComplex(b.cfg.ChannelID, &discordgo.MessageSend{
		Content: text,
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Unisciti", Style: discordgo.SuccessButton, CustomID: customID(tag, actJoin)},
		}}},
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}, opt)
	if err != nil {
		if voice != nil {
			if _, derr := b.api.ChannelDelete(voice.ID, opt); derr != nil {
				b.log.Warn("canale vocale non cancellato", "err", cleanErr(derr))
			}
		}
		return bridge.Session{}, fmt.Errorf("messaggio della sessione: %w", cleanErr(err))
	}
	b.tag, b.msgID = tag, msg.ID
	if voice != nil {
		b.voiceID = voice.ID
	}
	go b.loop(ctx)
	return bridge.Session{ID: tag}, nil
}

func (b *Bot) Invites() <-chan bridge.JoinRequest { return b.invites }

// SendTicket risponde in privato (messaggio effimero) con il link da
// copiare: Discord non rende cliccabili i link gdr://.
func (b *Bot) SendTicket(ctx context.Context, req bridge.JoinRequest, link string) error {
	var sb strings.Builder
	sb.WriteString("Ecco il tuo invito: vale 10 minuti e una volta sola.\n```\n")
	sb.WriteString(link)
	sb.WriteString("\n```\nCopialo e aprilo così:\n")
	sb.WriteString("- **Windows:** Win+R, incolla il link e premi Invio (dopo aver lanciato una volta `gdr --register-scheme`)\n")
	sb.WriteString("- **Linux:** `xdg-open \"…\"` con il link tra le virgolette (dopo `gdr --register-scheme`)\n")
	sb.WriteString("- **macOS:** dal Terminale, `./gdr \"…\"` con il link tra le virgolette\n")
	sb.WriteString("Il link non va condiviso: chi lo apre entra al tuo posto.")
	if b.voiceID != "" {
		fmt.Fprintf(&sb, "\nCanale vocale: <#%s>", b.voiceID)
	}
	content := sb.String()
	if len(content) > maxContent {
		_ = b.edit(ctx, req.Ref, "L'invito è troppo lungo per un messaggio Discord: avvisa il master.")
		return errors.New("invito troppo lungo per un messaggio Discord")
	}
	return b.edit(ctx, req.Ref, content)
}

func (b *Bot) Refuse(ctx context.Context, req bridge.JoinRequest, reason string) error {
	return b.edit(ctx, req.Ref, "Non posso farti entrare adesso: "+reason+".")
}

func (b *Bot) VoiceChannel(bridge.Session) (string, error) {
	if b.voiceID == "" {
		return "", nil
	}
	return "https://discord.com/channels/" + b.cfg.GuildID + "/" + b.voiceID, nil
}

// Close toglie il bottone dal messaggio della sessione e cancella il canale
// vocale.
func (b *Bot) Close(ctx context.Context, s bridge.Session) error {
	if s.ID != b.tag || b.msgID == "" {
		return errors.New("sessione sconosciuta")
	}
	opt := discordgo.WithContext(ctx)
	var errs []error
	content := "🎲 Sessione chiusa."
	_, err := b.api.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID: b.msgID, Channel: b.cfg.ChannelID, Content: &content, Components: &[]discordgo.MessageComponent{},
	}, opt)
	if err != nil {
		errs = append(errs, fmt.Errorf("messaggio della sessione: %w", cleanErr(err)))
	}
	if b.voiceID != "" {
		if _, err := b.api.ChannelDelete(b.voiceID, opt); err != nil {
			errs = append(errs, fmt.Errorf("canale vocale: %w", cleanErr(err)))
		}
	}
	return errors.Join(errs...)
}

// --- loop ---

func (b *Bot) loop(ctx context.Context) {
	defer close(b.invites)
	for {
		select {
		case <-ctx.Done():
			return
		case i := <-b.events:
			b.handle(ctx, i)
		}
	}
}

func (b *Bot) handle(ctx context.Context, i *discordgo.Interaction) {
	parts := strings.Split(i.MessageComponentData().CustomID, ":")
	if len(parts) < 3 || parts[0] != idPrefix || i.GuildID != b.cfg.GuildID {
		return
	}
	user := interactionUser(i)
	if user == nil || !IsSnowflake(user.ID) {
		return
	}
	if parts[1] != b.tag {
		b.reply(ctx, i, "Questa sessione è chiusa.")
		return
	}
	switch {
	case parts[2] == actJoin && len(parts) == 3:
		b.join(ctx, i, user.ID, displayName(i))
	case (parts[2] == actApprove || parts[2] == actDeny) && len(parts) == 4 && IsSnowflake(parts[3]):
		b.decide(ctx, i, user.ID, parts[3], parts[2] == actApprove)
	}
}

// join gestisce Unisciti: invito per chi è ammesso, richiesta al master per
// chi è nuovo.
func (b *Bot) join(ctx context.Context, i *discordgo.Interaction, uid, name string) {
	now := b.now()
	if t, ok := b.lastJoin[uid]; ok && now.Sub(t) < joinCooldown {
		b.reply(ctx, i, "Hai appena chiesto: aspetta qualche secondo.")
		return
	}
	b.lastJoin[uid] = now
	if _, ok := b.cfg.Players[uid]; ok || uid == b.cfg.MasterID {
		// L'invito arriva dopo: intanto Discord mostra "sta pensando…".
		err := b.api.InteractionRespond(i, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
		}, discordgo.WithContext(ctx))
		if err != nil {
			b.log.Warn("risposta a Unisciti non riuscita", "giocatore", name, "err", cleanErr(err))
			return
		}
		req := bridge.JoinRequest{UserID: uid, Name: name, Ref: i.AppID + ":" + i.Token}
		select {
		case b.invites <- req:
		default:
			_ = b.edit(ctx, req.Ref, "Troppe richieste insieme: riprova tra poco.")
		}
		return
	}
	if b.refused[uid] {
		b.reply(ctx, i, "Il master non ti ha ammesso a questa sessione.")
		return
	}
	if _, ok := b.pending[uid]; ok {
		b.reply(ctx, i, "Hai già chiesto di entrare: aspetta la risposta del master.")
		return
	}
	_, err := b.api.ChannelMessageSendComplex(b.cfg.ChannelID, &discordgo.MessageSend{
		Content: fmt.Sprintf("<@%s>: **%s** chiede di entrare nella sessione.", b.cfg.MasterID, escapeMarkdown(name)),
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Approva", Style: discordgo.SuccessButton, CustomID: customID(b.tag, actApprove, uid)},
			discordgo.Button{Label: "Rifiuta", Style: discordgo.DangerButton, CustomID: customID(b.tag, actDeny, uid)},
		}}},
		// Avvisa solo il master: il nome del giocatore non può menzionare
		// nessuno.
		AllowedMentions: &discordgo.MessageAllowedMentions{Users: []string{b.cfg.MasterID}},
	}, discordgo.WithContext(ctx))
	if err != nil {
		b.log.Warn("richiesta di ingresso non pubblicata", "giocatore", name, "err", cleanErr(err))
		b.reply(ctx, i, "Non riesco a chiedere al master di approvarti: riprova più tardi.")
		return
	}
	b.pending[uid] = name
	b.log.Info("nuovo giocatore in attesa di approvazione", "giocatore", name)
	b.reply(ctx, i, "Sei nuovo: ho chiesto al master di approvarti. Quando lo fa, premi di nuovo **Unisciti**.")
}

// decide gestisce Approva e Rifiuta, che valgono solo per il master.
func (b *Bot) decide(ctx context.Context, i *discordgo.Interaction, by, uid string, approve bool) {
	if by != b.cfg.MasterID {
		b.reply(ctx, i, "Solo il master può decidere chi entra.")
		return
	}
	name, ok := b.pending[uid]
	if !ok {
		b.reply(ctx, i, "Questa richiesta è già stata decisa.")
		return
	}
	delete(b.pending, uid)
	var content string
	if approve {
		b.cfg.Players[uid] = Player{Name: name, Approved: b.now().UTC()}
		if err := b.save(b.cfg); err != nil {
			b.log.Warn("lista dei giocatori non salvata: l'approvazione vale solo per questa sessione", "err", err)
		}
		delete(b.lastJoin, uid) // può premere subito Unisciti
		content = fmt.Sprintf("✅ **%s** è stato ammesso: ora può premere **Unisciti**.", escapeMarkdown(name))
		b.log.Info("giocatore approvato", "giocatore", name)
	} else {
		b.refused[uid] = true
		content = fmt.Sprintf("**%s** non è stato ammesso.", escapeMarkdown(name))
		b.log.Info("giocatore rifiutato", "giocatore", name)
	}
	err := b.api.InteractionRespond(i, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:         content,
			Components:      []discordgo.MessageComponent{},
			AllowedMentions: &discordgo.MessageAllowedMentions{},
		},
	}, discordgo.WithContext(ctx))
	if err != nil {
		b.log.Warn("messaggio di approvazione non aggiornato", "err", cleanErr(err))
	}
}

// reply risponde con un messaggio visibile solo a chi ha premuto.
func (b *Bot) reply(ctx context.Context, i *discordgo.Interaction, content string) {
	err := b.api.InteractionRespond(i, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: content, Flags: discordgo.MessageFlagsEphemeral,
			AllowedMentions: &discordgo.MessageAllowedMentions{},
		},
	}, discordgo.WithContext(ctx))
	if err != nil {
		b.log.Warn("risposta non recapitata", "err", cleanErr(err))
	}
}

// edit sostituisce la risposta rimandata all'interazione ref
// ("appID:token"). Il token dell'interazione non va nei log.
func (b *Bot) edit(ctx context.Context, ref, content string) error {
	app, token, ok := strings.Cut(ref, ":")
	if !ok || app == "" || token == "" {
		return errors.New("richiesta senza interazione")
	}
	_, err := b.api.InteractionResponseEdit(&discordgo.Interaction{AppID: app, Token: token},
		&discordgo.WebhookEdit{Content: &content, AllowedMentions: &discordgo.MessageAllowedMentions{}},
		discordgo.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("risposta al giocatore: %w", cleanErr(err))
	}
	return nil
}

// --- aiuti ---

func customID(parts ...string) string { return idPrefix + ":" + strings.Join(parts, ":") }

func newTag() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("sessione: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func interactionUser(i *discordgo.Interaction) *discordgo.User {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User
	}
	return i.User
}

// displayName è il nome con cui l'utente compare nel server.
func displayName(i *discordgo.Interaction) string {
	if i.Member != nil && strings.TrimSpace(i.Member.Nick) != "" {
		return i.Member.Nick
	}
	if u := interactionUser(i); u != nil {
		if strings.TrimSpace(u.GlobalName) != "" {
			return u.GlobalName
		}
		if strings.TrimSpace(u.Username) != "" {
			return u.Username
		}
	}
	return "Giocatore"
}

var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, `*`, `\*`, `_`, `\_`, "~", `\~`, "`", "\\`", `|`, `\|`, `>`, `\>`, `#`, `\#`, `[`, `\[`, `]`, `\]`, "@", "@​",
)

// escapeMarkdown rende inerte la formattazione Discord in un nome.
func escapeMarkdown(s string) string { return markdownEscaper.Replace(s) }

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// cleanErr toglie l'URL dagli errori di rete: per le interazioni contiene
// il loro token, che non deve finire nei log.
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s discord: %w", ue.Op, ue.Err)
	}
	return err
}
