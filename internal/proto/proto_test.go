package proto

import (
	"errors"
	"reflect"
	"testing"
)

func sampleSnapshot() Snapshot {
	return Snapshot{
		Version: 7,
		Width:   20,
		Height:  15,
		Blocked: []Pos{{X: 4, Y: 0}, {X: 4, Y: 1}},
		Tokens: []Token{
			{ID: "t1", OwnerID: "p1", Pos: Pos{X: 1, Y: 2}, Speed: 6},
			{ID: "t2", OwnerID: "p2", Pos: Pos{X: 3, Y: 4}, Speed: 6},
		},
	}
}

func TestRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		seq  uint64
		msg  Message
	}{
		{"hello", 1, Hello{Proto: Version, Name: "Alice"}},
		{"hello GM", 1, Hello{Proto: Version, Name: "Master", GMKey: "k"}},
		{"welcome", 1, Welcome{PlayerID: "p1", Role: RolePlayer, Tokens: []string{"t1"}, Snapshot: sampleSnapshot()}},
		{"intent move", 42, Intent{MoveToken: &MoveToken{TokenID: "t1", To: Pos{X: 5, Y: 6}}}},
		{"ack", 3, Ack{Ref: 42}},
		{"reject", 4, Reject{Ref: 42, Code: CodeNotAllowed, Reason: "il token non è tuo"}},
		{"entity update", 5, EntityUpdate{Version: 8, Token: Token{ID: "t1", OwnerID: "p1", Pos: Pos{X: 5, Y: 6}, Speed: 6}}},
		{"snapshot", 6, sampleSnapshot()},
		{"snapshot vuoto", 6, Snapshot{Width: 1, Height: 1}},
		{"snapshot request", 9, SnapshotRequest{}},
		{"ping", 10, Ping{Nonce: 123456789}},
		{"pong", 11, Pong{Nonce: 123456789}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := Encode(tc.seq, tc.msg)
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			seq, got, err := Decode(b)
			if err != nil {
				t.Fatalf("Decode(%s): %v", b, err)
			}
			if seq != tc.seq {
				t.Errorf("seq = %d, atteso %d", seq, tc.seq)
			}
			if !reflect.DeepEqual(got, tc.msg) {
				t.Errorf("messaggio = %#v, atteso %#v", got, tc.msg)
			}
		})
	}
}

// Il formato sul filo è un contratto con i client: questo test lo fissa.
func TestWireFormat(t *testing.T) {
	b, err := Encode(42, Intent{MoveToken: &MoveToken{TokenID: "t1", To: Pos{X: 5, Y: 6}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"intent","seq":42,"payload":{"move_token":{"token_id":"t1","to":{"x":5,"y":6}}}}`
	if string(b) != want {
		t.Errorf("formato = %s\natteso    %s", b, want)
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantErr error
	}{
		{"JSON non valido", `{"type":`, ErrInvalid},
		{"tipo sconosciuto", `{"type":"teleport","seq":1,"payload":{}}`, ErrUnknownType},
		{"tipo mancante", `{"seq":1}`, ErrUnknownType},
		{"payload del tipo sbagliato", `{"type":"ack","seq":1,"payload":{"ref":"x"}}`, ErrInvalid},
		{"payload non oggetto", `{"type":"hello","seq":1,"payload":[1,2]}`, ErrInvalid},
		{"intent senza azione", `{"type":"intent","seq":1,"payload":{}}`, ErrInvalid},
		{"intent senza payload", `{"type":"intent","seq":1}`, ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := Decode([]byte(tc.data)); !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
		})
	}
}

func TestEncodeNil(t *testing.T) {
	if _, err := Encode(1, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("errore = %v, atteso ErrInvalid", err)
	}
}
