package proto

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func sampleSnapshot() Snapshot {
	return Snapshot{
		Version: 7,
		Width:   20,
		Height:  15,
		Blocked: Area{{X: 4, Y: 0, N: 1}, {X: 4, Y: 1, N: 1}},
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
		{"hello con ticket", 1, Hello{Proto: Version, Ticket: "abc.def"}},
		{"hello con sessione", 1, Hello{Proto: Version, Session: "s3ss10n"}},
		{"welcome", 1, Welcome{PlayerID: "p1", Name: "Alice", Role: RolePlayer, Tokens: []string{"t1"},
			SessionToken: "tok", Snapshot: sampleSnapshot()}},
		{"intent move", 42, Intent{MoveToken: &MoveToken{TokenID: "t1", To: Pos{X: 5, Y: 6}}}},
		{"ack", 3, Ack{Ref: 42}},
		{"reject", 4, Reject{Ref: 42, Code: CodeNotAllowed, Reason: "il token non è tuo"}},
		{"entity update", 5, EntityUpdate{Version: 8, Token: Token{ID: "t1", OwnerID: "p1", Pos: Pos{X: 5, Y: 6}, Speed: 6, Name: "Alice"}}},
		{"snapshot", 6, sampleSnapshot()},
		{"snapshot vuoto", 6, Snapshot{Width: 1, Height: 1}},
		{"snapshot request", 9, SnapshotRequest{}},
		{"ping", 10, Ping{Nonce: 123456789}},
		{"pong", 11, Pong{Nonce: 123456789}},
		{"snapshot con nebbia", 12, Snapshot{
			Version: 3, Width: 4, Height: 2,
			Visible:  Area{{X: 0, Y: 0, N: 2}},
			Explored: Area{{X: 0, Y: 0, N: 3}, {X: 0, Y: 1, N: 1}},
			Blocked:  Area{{X: 2, Y: 0, N: 1}},
			Edges: []EdgeState{
				{EdgeRef{X: 1, Y: 0, Vertical: true}, EdgeDoorOpen},
				{EdgeRef{X: 0, Y: 1}, EdgeWall},
			},
			Tokens:   []Token{{ID: "npc-1", OwnerID: "gm", Pos: Pos{X: 1, Y: 0}, Speed: 6, Vision: 8, Hidden: true}},
			Revealed: Area{{X: 3, Y: 1, N: 1}},
			ViewAs:   "p2",
		}},
		{"vision delta", 13, VisionDelta{Version: 4, Seen: Area{{X: 1, Y: 1, N: 3}}, Unseen: Area{{X: 0, Y: 0, N: 1}}, Forgotten: Area{{X: 5, Y: 5, N: 2}}}},
		{"vision delta vuoto", 13, VisionDelta{Version: 4}},
		{"reveal chunks", 14, RevealChunks{Version: 5, Chunks: []Chunk{
			{X: 0, Y: 0, Cells: Area{{X: 0, Y: 0, N: 16}}, Blocked: Area{{X: 4, Y: 0, N: 1}},
				Edges: []EdgeState{{EdgeRef{X: 3, Y: 0, Vertical: true}, EdgeDoorClosed}}},
			{X: 1, Y: 0, Cleared: []EdgeRef{{X: 16, Y: 2}}},
		}}},
		{"entity enter", 15, EntityEnter{Version: 6, Token: Token{ID: "t-p2", OwnerID: "p2", Pos: Pos{X: 2, Y: 2}, Speed: 6, Vision: 12}}},
		{"entity leave", 16, EntityLeave{Version: 7, TokenID: "t-p2"}},
		{"apri porta", 17, Intent{OpenDoor: &DoorAction{Edge: EdgeRef{X: 3, Y: 0, Vertical: true}}}},
		{"chiudi porta", 18, Intent{CloseDoor: &DoorAction{Edge: EdgeRef{X: 3, Y: 1}}}},
		{"chiudi a chiave", 19, Intent{LockDoor: &DoorAction{Edge: EdgeRef{X: 3, Y: 1}}}},
		{"rivela", 20, Intent{RevealCells: &RevealCells{Cells: Area{{X: 0, Y: 0, N: 4}}}}},
		{"richiudi", 21, Intent{RevealCells: &RevealCells{Cells: Area{{X: 0, Y: 0, N: 4}}, Hide: true}}},
		{"crea PNG", 22, Intent{CreateToken: &CreateToken{Pos: Pos{X: 3, Y: 3}, Speed: 6, Vision: 8, Hidden: true}}},
		{"nascondi", 23, Intent{SetHidden: &SetHidden{TokenID: "npc-1", Hidden: true}}},
		{"vedi come", 24, Intent{ViewAs: &ViewAs{PlayerID: "p1"}}},
		{"vista completa", 25, Intent{ViewAs: &ViewAs{}}},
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
		{"hello senza credenziali", `{"type":"hello","seq":1,"payload":{"proto":2}}`, ErrInvalid},
		{"hello con nome e ticket", `{"type":"hello","seq":1,"payload":{"proto":2,"name":"a","ticket":"t"}}`, ErrInvalid},
		{"hello con ticket e sessione", `{"type":"hello","seq":1,"payload":{"proto":2,"ticket":"t","session":"s"}}`, ErrInvalid},
		{"hello con chiave GM senza nome", `{"type":"hello","seq":1,"payload":{"proto":2,"ticket":"t","gm_key":"k"}}`, ErrInvalid},
		{"hello con ticket enorme", `{"type":"hello","seq":1,"payload":{"proto":2,"ticket":"` + strings.Repeat("a", MaxCredentialLen+1) + `"}}`, ErrInvalid},
		{"intent senza azione", `{"type":"intent","seq":1,"payload":{}}`, ErrInvalid},
		{"intent senza payload", `{"type":"intent","seq":1}`, ErrInvalid},
		{"intent con due azioni", `{"type":"intent","seq":1,"payload":{"move_token":{"token_id":"t","to":{"x":1,"y":1}},"open_door":{"edge":{"x":1,"y":1}}}}`, ErrInvalid},
		{"tratto vuoto", `{"type":"vision_delta","seq":1,"payload":{"seen":[[1,1,0]]}}`, ErrInvalid},
		{"tratto negativo", `{"type":"vision_delta","seq":1,"payload":{"seen":[[-1,1,2]]}}`, ErrInvalid},
		{"tratto troppo lungo", `{"type":"vision_delta","seq":1,"payload":{"seen":[[0,0,4097]]}}`, ErrInvalid},
		{"tratto non array", `{"type":"vision_delta","seq":1,"payload":{"seen":[{"x":1}]}}`, ErrInvalid},
		{"rivelazione enorme", `{"type":"intent","seq":1,"payload":{"reveal_cells":{"cells":` + bigArea + `}}}`, ErrInvalid},
		{"snapshot enorme", `{"type":"snapshot","seq":1,"payload":{"visible":` + bigArea + `}}`, ErrInvalid},
		{"welcome enorme", `{"type":"welcome","seq":1,"payload":{"snapshot":{"explored":` + bigArea + `}}}`, ErrInvalid},
		{"chunk enormi", `{"type":"reveal_chunks","seq":1,"payload":{"chunks":[{"cells":` + bigArea + `}]}}`, ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := Decode([]byte(tc.data)); !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
		})
	}
}

// bigArea è un'area di MaxAreaCells+MaxRun caselle: oltre il limite.
var bigArea = func() string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i := 0; i <= MaxAreaCells/MaxRun; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, "[0,%d,%d]", i, MaxRun)
	}
	sb.WriteByte(']')
	return sb.String()
}()

func TestAreaWireFormat(t *testing.T) {
	b, err := Encode(1, VisionDelta{Version: 2, Seen: AreaOf([]Pos{{X: 1, Y: 0}, {X: 2, Y: 0}, {X: 0, Y: 3}})})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"vision_delta","seq":1,"payload":{"version":2,"seen":[[1,0,2],[0,3,1]]}}`
	if string(b) != want {
		t.Errorf("formato = %s\natteso    %s", b, want)
	}
}

func TestAreaOf(t *testing.T) {
	long := make([]Pos, MaxRun+2)
	for i := range long {
		long[i] = Pos{X: i, Y: 1}
	}
	tests := []struct {
		name  string
		cells []Pos
		want  Area
	}{
		{"vuota", nil, nil},
		{"disordinate e ripetute", []Pos{{X: 3, Y: 1}, {X: 0, Y: 0}, {X: 2, Y: 1}, {X: 1, Y: 0}, {X: 2, Y: 1}, {X: 5, Y: 1}},
			Area{{X: 0, Y: 0, N: 2}, {X: 2, Y: 1, N: 2}, {X: 5, Y: 1, N: 1}}},
		{"negative ignorate", []Pos{{X: -1, Y: 0}, {X: 0, Y: -2}, {X: 0, Y: 0}}, Area{{X: 0, Y: 0, N: 1}}},
		{"tratto spezzato a MaxRun", long, Area{{X: 0, Y: 1, N: MaxRun}, {X: MaxRun, Y: 1, N: 2}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := AreaOf(tc.cells)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("AreaOf = %v, atteso %v", got, tc.want)
			}
			if got.Len() != len(got.Cells()) {
				t.Errorf("Len = %d, Cells = %d", got.Len(), len(got.Cells()))
			}
		})
	}
	cells := []Pos{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 7, Y: 2}}
	if got := AreaOf(cells).Cells(); !reflect.DeepEqual(got, cells) {
		t.Errorf("andata e ritorno = %v", got)
	}
}

func TestEncodeNil(t *testing.T) {
	if _, err := Encode(1, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("errore = %v, atteso ErrInvalid", err)
	}
}
