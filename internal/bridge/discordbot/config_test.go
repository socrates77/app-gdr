package discordbot

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gdr", "discord.json")
	if _, err := LoadConfig(path); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("LoadConfig senza file = %v", err)
	}
	c := &Config{GuildID: guild, ChannelID: channel, MasterID: master,
		Players: map[string]Player{alice: {Name: "Alice", Approved: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.GuildID != guild || got.Players[alice].Name != "Alice" || !got.Players[alice].Approved.Equal(c.Players[alice].Approved) {
		t.Fatalf("LoadConfig = %+v", got)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("permessi = %v", fi.Mode().Perm())
		}
	}
	// Niente file temporanei rimasti.
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("file nella cartella: %v", entries)
	}
	// Senza giocatori la mappa c'è comunque.
	if err := SaveConfig(path, &Config{GuildID: guild, ChannelID: channel, MasterID: master}); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadConfig(path); err != nil || got.Players == nil {
		t.Fatalf("LoadConfig = %+v, %v", got, err)
	}
}

func TestConfigInvalid(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"json rotto":        "{",
		"server mancante":   `{"channel_id":"2","master_id":"3"}`,
		"canale non numero": `{"guild_id":"1","channel_id":"abc","master_id":"3"}`,
		"giocatore strano":  `{"guild_id":"1","channel_id":"2","master_id":"3","players":{"x":{"name":"X"}}}`,
	} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil || errors.Is(err, ErrNotConfigured) {
			t.Errorf("%s: LoadConfig = %v", name, err)
		}
	}
	if err := SaveConfig(filepath.Join(dir, "x.json"), &Config{GuildID: "1"}); err == nil {
		t.Fatal("salvata una configurazione non valida")
	}
}

func TestIsSnowflake(t *testing.T) {
	for s, want := range map[string]bool{
		"123456789012345678":    true,
		"1":                     true,
		"":                      false,
		"12a":                   false,
		"-1":                    false,
		"123456789012345678901": false,
	} {
		if IsSnowflake(s) != want {
			t.Errorf("IsSnowflake(%q) != %v", s, want)
		}
	}
}

func TestCleanToken(t *testing.T) {
	// Ha la forma di un token (tre parti separate da punti) ma non quella
	// di un token vero, che i controlli dei segreti riconoscerebbero.
	const tok = "token-finto-per-i-test.parte2.parte3"
	for in, ok := range map[string]bool{
		tok:                       true,
		"  " + tok + "\n":         true,
		"Bot " + tok:              true,
		"":                        false,
		"abc":                     false,
		"a.b.c d":                 false,
		strings.Repeat("a.", 150): false,
	} {
		got, err := CleanToken(in)
		if (err == nil) != ok {
			t.Errorf("CleanToken(%q) = %v", in, err)
		}
		if ok && got != tok {
			t.Errorf("CleanToken(%q) = %q", in, got)
		}
		if err != nil && in != "" && strings.Contains(err.Error(), in) {
			t.Errorf("l'errore ripete il token: %v", err)
		}
	}
}
