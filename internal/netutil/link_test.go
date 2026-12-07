package netutil

import (
	"reflect"
	"strings"
	"testing"
)

const testFP = "47DEQpj8HBSa-_TImW-5JCeuQeRkm5NMpJWZG3hSuFU"

// Un ticket vero: base64url con un punto.
const testTicket = "eyJ2IjoxfQ.c2lnbmF0dXJl-_"

func TestJoinLinkRoundTrip(t *testing.T) {
	l := JoinLink{
		Addrs:       []string{"192.168.1.10:7777", "[2001:db8::1]:7777", "host.example:7777"},
		Fingerprint: testFP,
		Ticket:      testTicket,
	}
	s := l.String()
	if !strings.HasPrefix(s, "gdr://join?") {
		t.Fatalf("link = %s", s)
	}
	if !IsJoinLink(s) {
		t.Fatal("IsJoinLink = false")
	}
	got, err := ParseJoinLink(s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, l) {
		t.Fatalf("ParseJoinLink = %+v, atteso %+v", got, l)
	}
}

func TestParseJoinLink(t *testing.T) {
	ok := "addr=1.2.3.4:7777&fp=" + testFP + "&ticket=" + testTicket
	tests := []struct {
		name string
		link string
		ok   bool
	}{
		{"valido", "gdr://join?" + ok, true},
		{"con barra", "gdr://join/?" + ok, true},
		{"maiuscole", "GDR://JOIN?" + ok, true},
		{"spazi attorno", "  gdr://join?" + ok + "\n", true},
		{"schema sbagliato", "http://join?" + ok, false},
		{"azione sbagliata", "gdr://leave?" + ok, false},
		{"percorso", "gdr://join/x?" + ok, false},
		{"utente", "gdr://u@join?" + ok, false},
		{"frammento", "gdr://join?" + ok + "#x", false},
		{"senza indirizzi", "gdr://join?fp=" + testFP + "&ticket=" + testTicket, false},
		{"indirizzo senza porta", "gdr://join?addr=1.2.3.4&fp=" + testFP + "&ticket=" + testTicket, false},
		{"troppi indirizzi", "gdr://join?" + strings.Repeat("addr=1.2.3.4:1&", MaxLinkAddrs+1) + "fp=" + testFP + "&ticket=" + testTicket, false},
		{"senza impronta", "gdr://join?addr=1.2.3.4:7777&ticket=" + testTicket, false},
		{"impronta corta", "gdr://join?addr=1.2.3.4:7777&fp=abc&ticket=" + testTicket, false},
		{"impronta ripetuta", "gdr://join?" + ok + "&fp=" + testFP, false},
		{"senza ticket", "gdr://join?addr=1.2.3.4:7777&fp=" + testFP, false},
		{"ticket enorme", "gdr://join?addr=1.2.3.4:7777&fp=" + testFP + "&ticket=" + strings.Repeat("a", 2049), false},
		{"parametro sconosciuto", "gdr://join?" + ok + "&x=1", false},
		{"link enorme", "gdr://join?" + ok + "&addr=" + strings.Repeat("a", MaxLinkLen), false},
		{"query illeggibile", "gdr://join?" + ok + "&%zz", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseJoinLink(tt.link)
			if (err == nil) != tt.ok {
				t.Fatalf("ParseJoinLink = %v", err)
			}
			// L'errore non ripete il ticket.
			if err != nil && strings.Contains(err.Error(), testTicket) {
				t.Fatalf("il ticket compare nell'errore: %v", err)
			}
		})
	}
}

func TestIsJoinLink(t *testing.T) {
	for s, want := range map[string]bool{
		"gdr://join?x": true,
		"GDR:x":        true,
		"gdr:":         false,
		"--join":       false,
		"gdrx://":      false,
		"":             false,
	} {
		if got := IsJoinLink(s); got != want {
			t.Errorf("IsJoinLink(%q) = %v", s, got)
		}
	}
}
