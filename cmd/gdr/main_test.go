package main

import (
	"io"
	"regexp"
	"slices"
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

func TestDemoRooms(t *testing.T) {
	w, spawn, err := demoWorld()
	if err != nil {
		t.Fatal(err)
	}
	if spawn != (world.Pos{X: 2, Y: 2}) {
		t.Errorf("spawn = %v", spawn)
	}
	kinds := map[world.Edge]int{}
	for _, e := range w.Edges() {
		kinds[e.Edge]++
	}
	if kinds[world.EdgeDoorClosed] != 4 || kinds[world.EdgeDoorOpen] != 1 || kinds[world.EdgeDoorLocked] != 1 {
		t.Errorf("porte = %v", kinds)
	}
	// Con le porte chiuse, dalla sala di partenza non si esce: tutte le
	// caselle raggiungibili hanno x < 7 e y < 6.
	for i := 0; i < 42; i++ {
		p, ok := w.FreeCellNear(spawn)
		if !ok {
			t.Fatalf("sala piena dopo %d token", i)
		}
		if p.X >= 7 || p.Y >= 6 {
			t.Fatalf("token %d in %v, fuori dalla sala", i, p)
		}
		id := world.TokenID(rune(0x100 + i))
		if err := w.AddToken(world.Token{ID: id, Pos: p}); err != nil {
			t.Fatal(err)
		}
	}
	if p, ok := w.FreeCellNear(spawn); ok {
		t.Errorf("la sala ha più di 42 caselle: %v", p)
	}
}

// testFP è un'impronta ben formata (SHA-256 in base64url).
const testFP = "47DEQpj8HBSa-_TImW-5JCeuQeRkm5NMpJWZG3hSuFU"

const testLink = "gdr://join?addr=192.168.1.10:7777&addr=[2001:db8::1]:7777&fp=" + testFP + "&ticket=abc.def"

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
		{"join", []string{"--join", "192.168.1.10:7777", "--fp", testFP, "--name", "Alice"}, false, "Alice"},
		{"join senza impronta", []string{"--join", "192.168.1.10:7777", "--name", "Alice"}, true, ""},
		{"join con impronta malformata", []string{"--join", "192.168.1.10:7777", "--fp", "abc", "--name", "Alice"}, true, ""},
		{"host per sviluppo", []string{"--host", ":7777", "--dev-name-join"}, false, defaultGMName},
		{"dev-name-join con join", []string{"--join", "a:1", "--fp", testFP, "--name", "A", "--dev-name-join"}, true, ""},
		{"host con inviti da terminale", []string{"--host", ":7777", "--dev-invites"}, false, defaultGMName},
		{"dev-invites con join", []string{"--join", "a:1", "--fp", testFP, "--name", "A", "--dev-invites"}, true, ""},
		{"host con pubblico", []string{"--host", ":7777", "--public", "gioco.example:7777", "--no-upnp"}, false, defaultGMName},
		{"pubblico senza porta", []string{"--host", ":7777", "--public", "gioco.example"}, true, ""},
		{"pubblico con join", []string{"--join", "a:1", "--fp", testFP, "--name", "A", "--public", "x:1"}, true, ""},
		{"no-upnp con join", []string{"--join", "a:1", "--fp", testFP, "--name", "A", "--no-upnp"}, true, ""},
		{"host con impronta", []string{"--host", ":7777", "--fp", testFP}, true, ""},
		{"nessuna modalità", nil, true, ""},
		{"entrambe", []string{"--host", ":7777", "--join", "a:1", "--name", "x"}, true, ""},
		{"join senza nome", []string{"--join", "192.168.1.10:7777", "--fp", testFP}, true, ""},
		{"join senza porta", []string{"--join", "192.168.1.10", "--fp", testFP, "--name", "A"}, true, ""},
		{"host senza porta", []string{"--host", "7777"}, true, ""},
		{"no-ui con join", []string{"--join", "a:1", "--fp", testFP, "--name", "A", "--no-ui"}, true, ""},
		{"log non valido", []string{"--host", ":1", "--log", "tanto"}, true, ""},
		{"argomenti in più", []string{"--host", ":1", "extra"}, true, ""},
		{"versione", []string{"--version"}, false, ""},
		{"link", []string{testLink}, false, ""},
		{"link con log", []string{"--log", "debug", testLink}, false, ""},
		{"link malformato", []string{"gdr://join?addr=1.2.3.4:1"}, true, ""},
		{"link con nome", []string{"--name", "A", testLink}, true, ""},
		{"link con host", []string{"--host", ":1", testLink}, true, ""},
		{"link con dev-invites", []string{"--dev-invites", testLink}, true, ""},
		{"discord-setup", []string{"--discord-setup"}, false, ""},
		{"discord-setup con host", []string{"--discord-setup", "--host", ":1"}, true, ""},
		{"link con discord-setup", []string{"--discord-setup", testLink}, true, ""},
		{"link con public", []string{"--public", "a.example:1", testLink}, true, ""},
		{"due link", []string{testLink, testLink}, true, ""},
		{"registra", []string{"--register-scheme"}, false, ""},
		{"togli registrazione", []string{"--unregister-scheme"}, false, ""},
		{"registra e togli", []string{"--register-scheme", "--unregister-scheme"}, true, ""},
		{"registra con host", []string{"--register-scheme", "--host", ":1"}, true, ""},
		{"versione con log non valido", []string{"--version", "--log", "tanto"}, true, ""},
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

// La versione segue il Semantic Versioning 2.0.0 (espressione regolare
// consigliata da semver.org).
func TestVersionIsSemVer(t *testing.T) {
	re := regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?` +
		`(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
	if !re.MatchString(version) {
		t.Errorf("versione %q non conforme a SemVer", version)
	}
	opts, err := parseFlags([]string{"--version"}, io.Discard)
	if err != nil || !opts.version {
		t.Errorf("--version: %+v, %v", opts, err)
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
	if got := joinAddrs("127.0.0.1:7777", 7777, nil); len(got) != 1 || got[0] != "127.0.0.1:7777" {
		t.Errorf("loopback: %v", got)
	}
	if got := joinAddrs("192.168.1.10:7777", 7777, nil); len(got) != 1 || got[0] != "192.168.1.10:7777" {
		t.Errorf("indirizzo specifico: %v", got)
	}
	if got := joinAddrs("192.168.1.10:7777", 7777, []string{"gioco.example:7777"}); len(got) != 2 || got[1] != "gioco.example:7777" {
		t.Errorf("indirizzo specifico e pubblico: %v", got)
	}
	all := joinAddrs(":7777", 7777, []string{"gioco.example:7777"})
	for _, a := range all {
		if strings.HasPrefix(a, "127.") || strings.HasPrefix(a, "[::1]") {
			t.Errorf("tutte le interfacce: elencato il loopback %s", a)
		}
	}
	if !slices.Contains(all, "gioco.example:7777") {
		t.Errorf("manca l'indirizzo pubblico: %v", all)
	}
}

func TestParseFlagsLink(t *testing.T) {
	opts, err := parseFlags([]string{testLink}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if opts.link == nil || len(opts.link.Addrs) != 2 || opts.link.Ticket != "abc.def" || opts.link.Fingerprint != testFP {
		t.Fatalf("link = %+v", opts.link)
	}
	// L'errore su un link sbagliato non riporta il ticket.
	_, err = parseFlags([]string{"gdr://join?addr=x&fp=" + testFP + "&ticket=segreto"}, io.Discard)
	if err == nil || strings.Contains(err.Error(), "segreto") {
		t.Fatalf("errore = %v", err)
	}
}
