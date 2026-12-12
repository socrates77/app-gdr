package discordbot

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"gdr/internal/bridge"
)

const (
	guild   = "100"
	channel = "200"
	parent  = "300"
	master  = "1"
	alice   = "1001"
	bob     = "1002"
	appID   = "900"
)

type response struct {
	token string
	resp  *discordgo.InteractionResponse
}

type editResp struct{ app, token, content string }

// fakeAPI registra le chiamate del bot a Discord.
type fakeAPI struct {
	mu        sync.Mutex
	failVoice bool
	failSend  bool
	sent      []*discordgo.MessageSend
	edited    []*discordgo.MessageEdit
	created   []discordgo.GuildChannelCreateData
	deleted   []string
	responses []response
	edits     []editResp
}

func (f *fakeAPI) Channel(id string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	return &discordgo.Channel{ID: id, GuildID: guild, ParentID: parent}, nil
}

func (f *fakeAPI) GuildChannelCreateComplex(_ string, d discordgo.GuildChannelCreateData, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failVoice {
		return nil, errors.New("Missing Permissions")
	}
	f.created = append(f.created, d)
	return &discordgo.Channel{ID: "400", GuildID: guild}, nil
}

func (f *fakeAPI) ChannelDelete(id string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, id)
	return &discordgo.Channel{ID: id}, nil
}

func (f *fakeAPI) ChannelMessageSendComplex(_ string, d *discordgo.MessageSend, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSend {
		return nil, errors.New("Missing Access")
	}
	f.sent = append(f.sent, d)
	return &discordgo.Message{ID: "500"}, nil
}

func (f *fakeAPI) ChannelMessageEditComplex(m *discordgo.MessageEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edited = append(f.edited, m)
	return &discordgo.Message{ID: m.ID}, nil
}

func (f *fakeAPI) InteractionRespond(i *discordgo.Interaction, r *discordgo.InteractionResponse, _ ...discordgo.RequestOption) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses = append(f.responses, response{i.Token, r})
	return nil
}

func (f *fakeAPI) InteractionResponseEdit(i *discordgo.Interaction, e *discordgo.WebhookEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edits = append(f.edits, editResp{i.AppID, i.Token, *e.Content})
	return &discordgo.Message{}, nil
}

// lastResponse è l'ultima risposta a un'interazione.
func (f *fakeAPI) lastResponse(t *testing.T) response {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.responses) == 0 {
		t.Fatal("nessuna risposta")
	}
	return f.responses[len(f.responses)-1]
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// click è un clic su un bottone nel server configurato.
func click(customID, userID, nick, token string) *discordgo.Interaction {
	return &discordgo.Interaction{
		Type:    discordgo.InteractionMessageComponent,
		AppID:   appID,
		Token:   token,
		GuildID: guild,
		Member:  &discordgo.Member{Nick: nick, User: &discordgo.User{ID: userID, Username: "u" + userID}},
		Data:    discordgo.MessageComponentInteractionData{CustomID: customID},
	}
}

// testBot crea un bot con una sessione già aperta (tag "t1") senza loop: i
// test chiamano handle direttamente.
func testBot(players map[string]Player) (*Bot, *fakeAPI, *[]Config) {
	f := &fakeAPI{}
	var saved []Config
	cfg := &Config{GuildID: guild, ChannelID: channel, MasterID: master, Players: players}
	b := newBot(f, cfg, func(c *Config) error {
		cp := *c
		cp.Players = make(map[string]Player)
		for k, v := range c.Players {
			cp.Players[k] = v
		}
		saved = append(saved, cp)
		return nil
	}, quiet)
	b.tag, b.msgID, b.voiceID = "t1", "500", "400"
	return b, f, &saved
}

func ephemeral(t *testing.T, r response, want string) {
	t.Helper()
	if r.resp.Type != discordgo.InteractionResponseChannelMessageWithSource ||
		r.resp.Data.Flags != discordgo.MessageFlagsEphemeral || !strings.Contains(r.resp.Data.Content, want) {
		t.Fatalf("risposta = %d %q, attesa effimera con %q", r.resp.Type, r.resp.Data.Content, want)
	}
}

func TestCreateSessionAndClose(t *testing.T) {
	f := &fakeAPI{}
	b := newBot(f, &Config{GuildID: guild, ChannelID: channel, MasterID: master}, nil, quiet)
	ctx, cancel := context.WithCancel(context.Background())
	s, err := b.CreateSession(ctx, bridge.SessionConfig{Title: "Le *rovine*"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.created) != 1 || f.created[0].Type != discordgo.ChannelTypeGuildVoice || f.created[0].ParentID != parent {
		t.Fatalf("canale vocale = %+v", f.created)
	}
	msg := f.sent[0]
	if !strings.Contains(msg.Content, `Le \*rovine\*`) || !strings.Contains(msg.Content, "<#400>") {
		t.Fatalf("messaggio = %q", msg.Content)
	}
	btn := msg.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.Button)
	if btn.CustomID != "gdr:"+s.ID+":join" {
		t.Fatalf("bottone = %q", btn.CustomID)
	}
	if v, _ := b.VoiceChannel(s); v != "https://discord.com/channels/100/400" {
		t.Fatalf("voce = %q", v)
	}

	// Dal gateway al loop: un clic del master dà un invito.
	b.receive(click(btn.CustomID, master, "", "tok-m"))
	select {
	case req := <-b.Invites():
		if req.UserID != master || req.Ref != appID+":tok-m" {
			t.Fatalf("richiesta = %+v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("richiesta non arrivata")
	}

	cancel()
	if _, ok := <-b.Invites(); ok {
		t.Fatal("Invites aperto dopo la fine")
	}
	if err := b.Close(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(f.edited) != 1 || *f.edited[0].Components == nil || len(*f.edited[0].Components) != 0 ||
		!strings.Contains(*f.edited[0].Content, "chiusa") {
		t.Fatalf("messaggio chiuso = %+v", f.edited)
	}
	if len(f.deleted) != 1 || f.deleted[0] != "400" {
		t.Fatalf("canali cancellati = %v", f.deleted)
	}
}

func TestCreateSessionWithoutVoice(t *testing.T) {
	f := &fakeAPI{failVoice: true}
	b := newBot(f, &Config{GuildID: guild, ChannelID: channel, MasterID: master}, nil, quiet)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := b.CreateSession(ctx, bridge.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := b.VoiceChannel(s); v != "" || strings.Contains(f.sent[0].Content, "<#") {
		t.Fatalf("voce = %q, messaggio %q", v, f.sent[0].Content)
	}
	if err := b.Close(context.Background(), s); err != nil || len(f.deleted) != 0 {
		t.Fatalf("Close = %v, cancellati %v", err, f.deleted)
	}
}

func TestCreateSessionFails(t *testing.T) {
	f := &fakeAPI{failSend: true}
	b := newBot(f, &Config{GuildID: guild, ChannelID: channel, MasterID: master}, nil, quiet)
	if _, err := b.CreateSession(context.Background(), bridge.SessionConfig{}); err == nil {
		t.Fatal("errore atteso")
	}
	// Il canale vocale creato non resta orfano.
	if len(f.deleted) != 1 {
		t.Fatalf("canali cancellati = %v", f.deleted)
	}
}

func TestApprovedPlayerGetsInvite(t *testing.T) {
	b, f, _ := testBot(map[string]Player{alice: {Name: "Alice"}})
	b.handle(context.Background(), click("gdr:t1:join", alice, "Ali", "tok-a"))
	r := f.lastResponse(t)
	if r.resp.Type != discordgo.InteractionResponseDeferredChannelMessageWithSource ||
		r.resp.Data.Flags != discordgo.MessageFlagsEphemeral {
		t.Fatalf("risposta = %+v", r.resp)
	}
	req := <-b.Invites()
	if req.UserID != alice || req.Name != "Ali" {
		t.Fatalf("richiesta = %+v", req)
	}

	link := "gdr://join?addr=1.2.3.4:7777&fp=x&ticket=SEGRETO"
	if err := b.SendTicket(context.Background(), req, link); err != nil {
		t.Fatal(err)
	}
	e := f.edits[0]
	if e.app != appID || e.token != "tok-a" || !strings.Contains(e.content, "```\n"+link+"\n```") ||
		!strings.Contains(e.content, "<#400>") {
		t.Fatalf("invito = %+v", e)
	}
	if err := b.Refuse(context.Background(), req, bridge.ReasonUnavailable); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.edits[1].content, bridge.ReasonUnavailable) {
		t.Fatalf("rifiuto = %q", f.edits[1].content)
	}

	// Un secondo clic subito dopo non crea un altro invito.
	b.handle(context.Background(), click("gdr:t1:join", alice, "Ali", "tok-a2"))
	ephemeral(t, f.lastResponse(t), "aspetta")
	select {
	case <-b.Invites():
		t.Fatal("secondo invito")
	default:
	}
	// Passato l'intervallo, sì.
	b.now = func() time.Time { return time.Now().Add(joinCooldown) }
	b.handle(context.Background(), click("gdr:t1:join", alice, "Ali", "tok-a3"))
	if req := <-b.Invites(); req.Ref != appID+":tok-a3" {
		t.Fatalf("richiesta = %+v", req)
	}
}

func TestNewPlayerApproval(t *testing.T) {
	b, f, saved := testBot(nil)
	ctx := context.Background()
	b.handle(ctx, click("gdr:t1:join", bob, "Bob @everyone", "tok-b"))
	ephemeral(t, f.lastResponse(t), "ho chiesto al master")
	if len(f.sent) != 1 {
		t.Fatalf("messaggi = %d", len(f.sent))
	}
	ask := f.sent[0]
	if !strings.Contains(ask.Content, "<@"+master+">") || strings.Contains(ask.Content, "@everyone") {
		t.Fatalf("richiesta = %q", ask.Content)
	}
	if m := ask.AllowedMentions; m == nil || len(m.Users) != 1 || m.Users[0] != master || len(m.Parse) != 0 {
		t.Fatalf("menzioni = %+v", ask.AllowedMentions)
	}
	row := ask.Components[0].(discordgo.ActionsRow)
	approve := row.Components[0].(discordgo.Button).CustomID
	if approve != "gdr:t1:ok:"+bob || row.Components[1].(discordgo.Button).CustomID != "gdr:t1:no:"+bob {
		t.Fatalf("bottoni = %+v", row)
	}
	select {
	case <-b.Invites():
		t.Fatal("invito prima dell'approvazione")
	default:
	}

	// Un altro clic: niente seconda richiesta al master.
	b.now = func() time.Time { return time.Now().Add(joinCooldown) }
	b.handle(ctx, click("gdr:t1:join", bob, "Bob", "tok-b2"))
	ephemeral(t, f.lastResponse(t), "già chiesto")
	if len(f.sent) != 1 {
		t.Fatal("seconda richiesta al master")
	}

	// Solo il master approva.
	b.handle(ctx, click(approve, alice, "Alice", "tok-x"))
	ephemeral(t, f.lastResponse(t), "Solo il master")
	b.handle(ctx, click(approve, master, "", "tok-m"))
	r := f.lastResponse(t)
	if r.resp.Type != discordgo.InteractionResponseUpdateMessage || len(r.resp.Data.Components) != 0 ||
		!strings.Contains(r.resp.Data.Content, "ammesso") {
		t.Fatalf("aggiornamento = %+v", r.resp)
	}
	if len(*saved) != 1 || (*saved)[0].Players[bob].Name != "Bob @everyone" {
		t.Fatalf("salvataggi = %+v", *saved)
	}
	// Un secondo clic su Approva non fa nulla.
	b.handle(ctx, click(approve, master, "", "tok-m2"))
	ephemeral(t, f.lastResponse(t), "già stata decisa")

	// Ora Bob riceve l'invito, anche senza aspettare.
	b.now = time.Now
	b.handle(ctx, click("gdr:t1:join", bob, "Bob", "tok-b3"))
	if req := <-b.Invites(); req.UserID != bob {
		t.Fatalf("richiesta = %+v", req)
	}
}

func TestDeniedPlayer(t *testing.T) {
	b, f, saved := testBot(nil)
	ctx := context.Background()
	b.handle(ctx, click("gdr:t1:join", bob, "Bob", "tok-b"))
	b.handle(ctx, click("gdr:t1:no:"+bob, master, "", "tok-m"))
	if r := f.lastResponse(t); !strings.Contains(r.resp.Data.Content, "non è stato ammesso") {
		t.Fatalf("aggiornamento = %q", r.resp.Data.Content)
	}
	if len(*saved) != 0 {
		t.Fatal("un rifiuto non si salva")
	}
	b.now = func() time.Time { return time.Now().Add(joinCooldown) }
	b.handle(ctx, click("gdr:t1:join", bob, "Bob", "tok-b2"))
	ephemeral(t, f.lastResponse(t), "non ti ha ammesso")
	if len(f.sent) != 1 {
		t.Fatal("nuova richiesta al master dopo il rifiuto")
	}
}

func TestIgnoredInteractions(t *testing.T) {
	b, f, _ := testBot(map[string]Player{alice: {Name: "Alice"}})
	ctx := context.Background()
	// Bottone di una sessione vecchia.
	b.handle(ctx, click("gdr:vecchia:join", alice, "", "tok-1"))
	ephemeral(t, f.lastResponse(t), "chiusa")
	n := len(f.responses)
	for _, i := range []*discordgo.Interaction{
		click("altro:t1:join", alice, "", "tok-2"),
		click("gdr:t1:ok:abc", master, "", "tok-3"),
		click("gdr:t1:join:x", alice, "", "tok-4"),
		func() *discordgo.Interaction {
			i := click("gdr:t1:join", alice, "", "tok-5")
			i.GuildID = "999"
			return i
		}(),
	} {
		b.handle(ctx, i)
	}
	if len(f.responses) != n {
		t.Fatalf("risposte a interazioni da ignorare: %d", len(f.responses)-n)
	}
	select {
	case <-b.Invites():
		t.Fatal("invito da un'interazione da ignorare")
	default:
	}
}

func TestSendTicketTooLong(t *testing.T) {
	b, f, _ := testBot(nil)
	req := bridge.JoinRequest{UserID: alice, Name: "Alice", Ref: appID + ":tok"}
	if err := b.SendTicket(context.Background(), req, strings.Repeat("a", maxContent)); err == nil {
		t.Fatal("errore atteso")
	}
	if len(f.edits) != 1 || strings.Contains(f.edits[0].content, "aaaa") {
		t.Fatalf("risposte = %+v", f.edits)
	}
	if err := b.SendTicket(context.Background(), bridge.JoinRequest{Ref: "senza"}, "x"); err == nil {
		t.Fatal("errore atteso per un riferimento non valido")
	}
}

func TestCleanErr(t *testing.T) {
	err := &url.Error{Op: "Patch", URL: "https://discord.com/api/v9/webhooks/900/SEGRETO/messages/@original",
		Err: errors.New("connection refused")}
	got := cleanErr(err).Error()
	if strings.Contains(got, "SEGRETO") || !strings.Contains(got, "connection refused") {
		t.Fatalf("cleanErr = %q", got)
	}
	other := errors.New("HTTP 403 Forbidden")
	if cleanErr(other) != other {
		t.Fatal("errore cambiato")
	}
}

func TestEscapeMarkdown(t *testing.T) {
	if got := escapeMarkdown("**a**_b_ @everyone `c`"); got != "\\*\\*a\\*\\*\\_b\\_ @​everyone \\`c\\`" {
		t.Fatalf("escapeMarkdown = %q", got)
	}
}
