package main

import (
	"io"
	"strings"
	"testing"

	"gdr/internal/world"
)

func TestDemoWorld(t *testing.T) {
	w, spawn, err := demoWorld()
	if err != nil {
		t.Fatal(err)
	}
	if x, y := w.Size(); x != 20 || y != 15 {
		t.Errorf("dimensioni %dx%d, attese 20x15", x, y)
	}
	if w.Blocked(spawn) {
		t.Error("spawn su una cella bloccata")
	}
	// Otto giocatori devono trovare posto vicino allo spawn.
	for i := 0; i < 8; i++ {
		p, ok := w.FreeCellNear(spawn)
		if !ok {
			t.Fatalf("nessuna cella libera per il giocatore %d", i+1)
		}
		id := world.PlayerID(rune('a' + i))
		if err := w.AddToken(world.Token{ID: world.TokenID(id), OwnerID: id, Pos: p, Speed: 6}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParseMapErrors(t *testing.T) {
	tests := map[string][]string{
		"vuota":            nil,
		"righe disuguali":  {"S..", ".."},
		"carattere strano": {"S.x"},
		"senza spawn":      {"..."},
	}
	for name, rows := range tests {
		if _, _, err := parseMap(rows); err == nil {
			t.Errorf("%s: nessun errore", name)
		}
	}
}

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantErr  bool
		wantName string
	}{
		{"host", []string{"--host", ":7777"}, false, defaultGMName},
		{"host con nome", []string{"--host", ":7777", "--name", "Ale"}, false, "Ale"},
		{"host senza ui", []string{"--host", "127.0.0.1:0", "--no-ui"}, false, defaultGMName},
		{"join", []string{"--join", "192.168.1.10:7777", "--name", "Alice"}, false, "Alice"},
		{"nessuna modalità", nil, true, ""},
		{"entrambe", []string{"--host", ":7777", "--join", "a:1", "--name", "x"}, true, ""},
		{"join senza nome", []string{"--join", "192.168.1.10:7777"}, true, ""},
		{"join senza porta", []string{"--join", "192.168.1.10", "--name", "A"}, true, ""},
		{"host senza porta", []string{"--host", "7777"}, true, ""},
		{"no-ui con join", []string{"--join", "a:1", "--name", "A", "--no-ui"}, true, ""},
		{"log non valido", []string{"--host", ":1", "--log", "tanto"}, true, ""},
		{"argomenti in più", []string{"--host", ":1", "extra"}, true, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := parseFlags(tc.args, io.Discard)
			if (err != nil) != tc.wantErr {
				t.Fatalf("errore = %v, atteso errore: %v", err, tc.wantErr)
			}
			if err == nil && opts.name != tc.wantName {
				t.Errorf("nome = %q, atteso %q", opts.name, tc.wantName)
			}
		})
	}
}

func TestLocalDialHost(t *testing.T) {
	for in, want := range map[string]string{
		":7777": "127.0.0.1", "0.0.0.0:7777": "127.0.0.1", "[::]:7777": "127.0.0.1",
		"192.168.1.10:7777": "192.168.1.10", "localhost:7777": "localhost",
	} {
		if got := localDialHost(in); got != want {
			t.Errorf("localDialHost(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestJoinAddrs(t *testing.T) {
	if got := joinAddrs("127.0.0.1:7777", 7777); len(got) != 1 || got[0] != "127.0.0.1:7777" {
		t.Errorf("loopback: %v", got)
	}
	if got := joinAddrs("192.168.1.10:7777", 7777); len(got) != 1 || got[0] != "192.168.1.10:7777" {
		t.Errorf("indirizzo specifico: %v", got)
	}
	for _, a := range joinAddrs(":7777", 7777) {
		if strings.HasPrefix(a, "127.") {
			t.Errorf("tutte le interfacce: elencato il loopback %s", a)
		}
	}
}
