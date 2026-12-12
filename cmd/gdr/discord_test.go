package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"gdr/internal/bridge/discordbot"
)

func TestAskIDs(t *testing.T) {
	// Un valore non numerico viene richiesto di nuovo.
	in := "100\nabc\n200\n1\n"
	var out strings.Builder
	cfg, err := askIDs(bufio.NewReader(strings.NewReader(in)), &out, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GuildID != "100" || cfg.ChannelID != "200" || cfg.MasterID != "1" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if !strings.Contains(out.String(), "serve un numero") {
		t.Fatalf("uscita:\n%s", out.String())
	}

	// Invio tiene i valori salvati e i giocatori approvati restano.
	old := &discordbot.Config{GuildID: "100", ChannelID: "200", MasterID: "1",
		Players: map[string]discordbot.Player{"1001": {Name: "Alice"}}}
	cfg, err = askIDs(bufio.NewReader(strings.NewReader("\n300\n\n")), io.Discard, old)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GuildID != "100" || cfg.ChannelID != "300" || cfg.MasterID != "1" || cfg.Players["1001"].Name != "Alice" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if old.ChannelID != "200" {
		t.Fatal("modificata la configurazione vecchia")
	}

	// Ingresso finito prima del tempo.
	if _, err := askIDs(bufio.NewReader(strings.NewReader("100\n")), io.Discard, nil); err == nil {
		t.Fatal("errore atteso")
	}
}

type fakeSetupAPI struct {
	userErr, chanErr, memberErr error
	ch                          *discordgo.Channel
}

func (f fakeSetupAPI) User(string, ...discordgo.RequestOption) (*discordgo.User, error) {
	return &discordgo.User{Username: "GdRBot"}, f.userErr
}

func (f fakeSetupAPI) Channel(string, ...discordgo.RequestOption) (*discordgo.Channel, error) {
	return f.ch, f.chanErr
}

func (f fakeSetupAPI) GuildMember(string, string, ...discordgo.RequestOption) (*discordgo.Member, error) {
	return &discordgo.Member{User: &discordgo.User{Username: "master"}}, f.memberErr
}

func TestVerifySetup(t *testing.T) {
	cfg := &discordbot.Config{GuildID: "100", ChannelID: "200", MasterID: "1"}
	good := &discordgo.Channel{ID: "200", GuildID: "100", Name: "sessioni", Type: discordgo.ChannelTypeGuildText}
	summary, err := verifySetup(context.Background(), fakeSetupAPI{ch: good}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "GdRBot") || !strings.Contains(summary, "#sessioni") || !strings.Contains(summary, "master") {
		t.Fatalf("riassunto = %q", summary)
	}
	unauthorized := &discordgo.RESTError{Response: &http.Response{Status: "401 Unauthorized"},
		Message: &discordgo.APIErrorMessage{Message: "401: Unauthorized"}}
	for name, api := range map[string]fakeSetupAPI{
		"token":        {userErr: unauthorized, ch: good},
		"canale":       {chanErr: errors.New("Missing Access"), ch: good},
		"altro server": {ch: &discordgo.Channel{GuildID: "999", Type: discordgo.ChannelTypeGuildText}},
		"vocale":       {ch: &discordgo.Channel{GuildID: "100", Type: discordgo.ChannelTypeGuildVoice}},
		"master":       {memberErr: errors.New("Unknown Member"), ch: good},
	} {
		if _, err := verifySetup(context.Background(), api, cfg); err == nil {
			t.Errorf("%s: errore atteso", name)
		}
	}
	_, err = verifySetup(context.Background(), fakeSetupAPI{userErr: unauthorized, ch: good}, cfg)
	if !strings.Contains(err.Error(), "401 Unauthorized") {
		t.Fatalf("errore = %v", err)
	}
}
