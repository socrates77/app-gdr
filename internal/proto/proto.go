package proto

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Version è la versione del protocollo; il client la manda nell'Hello.
// La 2 introduce ticket e token di sessione (Fase 3).
const Version = 2

// MaxCredentialLen è la lunghezza massima di ticket e token di sessione
// nell'Hello.
const MaxCredentialLen = 2048

// MsgType è il tipo di un messaggio nella busta.
type MsgType string

const (
	TypeHello           MsgType = "hello"            // C → H
	TypeWelcome         MsgType = "welcome"          // H → C
	TypeIntent          MsgType = "intent"           // C → H
	TypeAck             MsgType = "ack"              // H → C
	TypeReject          MsgType = "reject"           // H → C
	TypeEntityUpdate    MsgType = "entity_update"    // H → C
	TypeSnapshot        MsgType = "snapshot"         // H → C
	TypeSnapshotRequest MsgType = "snapshot_request" // C → H
	TypePing            MsgType = "ping"             // H ↔ C
	TypePong            MsgType = "pong"             // H ↔ C
	TypeVisionDelta     MsgType = "vision_delta"     // H → C
	TypeRevealChunks    MsgType = "reveal_chunks"    // H → C
	TypeEntityEnter     MsgType = "entity_enter"     // H → C
	TypeEntityLeave     MsgType = "entity_leave"     // H → C
)

// ChunkSize è il lato dei chunk con cui l'host impacchetta il terreno
// scoperto (RevealChunks).
const ChunkSize = 16

// Stati di un bordo (EdgeState.State).
const (
	EdgeWall       = "wall"
	EdgeDoorClosed = "door_closed"
	EdgeDoorOpen   = "door_open"
	EdgeDoorLocked = "door_locked"
)

// Ruoli trasmessi nel Welcome.
const (
	RolePlayer = "player"
	RoleGM     = "gm"
)

// Codici di rifiuto (Reject.Code), stabili e confrontabili dal client.
const (
	CodeBadRequest  = "bad_request"
	CodeNotAllowed  = "not_allowed"
	CodeUnknown     = "unknown_token"
	CodeOutOfBounds = "out_of_bounds"
	CodeBlocked     = "blocked"
	CodeOccupied    = "occupied"
	CodeSamePos     = "same_position"
	CodeUnreachable = "unreachable"
	CodeTooFar      = "too_far"
	CodeNameInUse   = "name_in_use"
	CodeGMOnly      = "gm_only"
	CodeNoDoor      = "no_door"
	CodeLocked      = "locked"
	CodeNotAdjacent = "not_adjacent"
	CodeSameState   = "same_state"
	CodeUnknownUser = "unknown_player"
	CodeVersion     = "protocol_version"
	CodeBadTicket   = "bad_ticket"  // ticket non valido, scaduto o già usato
	CodeBadSession  = "bad_session" // token di sessione non valido o scaduto
	// CodeReplaced è il motivo di chiusura del WebSocket (non un Reject)
	// quando lo stesso giocatore entra da un'altra connessione.
	CodeReplaced = "replaced"
	// CodeRateLimited è il motivo del Reject per un messaggio scartato
	// perché il client ne manda troppi, e il motivo di chiusura del
	// WebSocket se continua.
	CodeRateLimited = "rate_limited"
	CodeInternal    = "internal"
)

// Errori di decodifica.
var (
	ErrUnknownType = errors.New("tipo di messaggio sconosciuto")
	ErrInvalid     = errors.New("messaggio non valido")
)

// Envelope è la busta comune a tutti i messaggi. Seq è il contatore del
// mittente, crescente per connessione.
type Envelope struct {
	Type    MsgType         `json:"type"`
	Seq     uint64          `json:"seq"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Message è un payload trasportabile nella busta.
type Message interface {
	Type() MsgType
}

// Pos è una casella della griglia.
type Pos struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Token è lo stato di un token come lo vede il destinatario. Hidden arriva
// vero solo al GM e al proprietario: agli altri un token nascosto non arriva.
type Token struct {
	ID      string `json:"id"`
	OwnerID string `json:"owner_id"`
	Pos     Pos    `json:"pos"`
	Speed   int    `json:"speed"`
	Vision  int    `json:"vision"`
	Hidden  bool   `json:"hidden,omitempty"`
	Name    string `json:"name,omitempty"` // nome del proprietario; vuoto per i PNG
}

// EdgeRef identifica un bordo: se Vertical è il lato ovest della casella
// (X,Y), altrimenti il lato nord.
type EdgeRef struct {
	X        int  `json:"x"`
	Y        int  `json:"y"`
	Vertical bool `json:"vertical,omitempty"`
}

// EdgeState è un bordo non vuoto con il suo stato (Edge*), come l'ha visto il
// destinatario l'ultima volta.
type EdgeState struct {
	EdgeRef
	State string `json:"state"`
}

// Hello apre la sessione con esattamente una credenziale:
//   - Ticket: invito firmato dall'host (arriva da Discord), monouso;
//   - Session: token di sessione ricevuto in un Welcome precedente, per
//     rientrare dopo una disconnessione;
//   - Name: solo per la UI del master (insieme a GMKey, la chiave casuale che
//     l'host le consegna) o se l'host permette l'ingresso col nome (sviluppo).
type Hello struct {
	Proto   int    `json:"proto"`
	Name    string `json:"name,omitempty"`
	GMKey   string `json:"gm_key,omitempty"`
	Ticket  string `json:"ticket,omitempty"`
	Session string `json:"session,omitempty"`
}

// Welcome conferma l'ingresso e porta lo snapshot iniziale. SessionToken è
// il token per rientrare senza un nuovo ticket: sostituisce il precedente.
type Welcome struct {
	PlayerID     string   `json:"player_id"`
	Name         string   `json:"name"`
	Role         string   `json:"role"`
	Tokens       []string `json:"tokens"` // token controllati dal giocatore
	SessionToken string   `json:"session_token,omitempty"`
	Snapshot     Snapshot `json:"snapshot"`
}

// Intent è un'azione proposta dal client. Deve avere esattamente un'azione.
// Quelle marcate (GM) sono riservate al master.
type Intent struct {
	MoveToken   *MoveToken   `json:"move_token,omitempty"`
	OpenDoor    *DoorAction  `json:"open_door,omitempty"`
	CloseDoor   *DoorAction  `json:"close_door,omitempty"`   // per il GM toglie anche la chiave
	LockDoor    *DoorAction  `json:"lock_door,omitempty"`    // (GM)
	RevealCells *RevealCells `json:"reveal_cells,omitempty"` // (GM)
	CreateToken *CreateToken `json:"create_token,omitempty"` // (GM) un PNG
	SetHidden   *SetHidden   `json:"set_hidden,omitempty"`   // (GM)
	ViewAs      *ViewAs      `json:"view_as,omitempty"`      // (GM)
}

// actions conta le azioni presenti nell'intent.
func (in Intent) actions() int {
	n := 0
	for _, set := range []bool{
		in.MoveToken != nil, in.OpenDoor != nil, in.CloseDoor != nil, in.LockDoor != nil,
		in.RevealCells != nil, in.CreateToken != nil, in.SetHidden != nil, in.ViewAs != nil,
	} {
		if set {
			n++
		}
	}
	return n
}

// DoorAction indica la porta su cui agire.
type DoorAction struct {
	Edge EdgeRef `json:"edge"`
}

// RevealCells rivela a tutti i giocatori le caselle date, o le richiude se
// Hide è vero (pennello del master).
type RevealCells struct {
	Cells Area `json:"cells"`
	Hide  bool `json:"hide,omitempty"`
}

// CreateToken crea un PNG del master.
type CreateToken struct {
	Pos    Pos  `json:"pos"`
	Speed  int  `json:"speed"`
	Vision int  `json:"vision"`
	Hidden bool `json:"hidden,omitempty"`
}

// SetHidden nasconde o mostra un token ai giocatori.
type SetHidden struct {
	TokenID string `json:"token_id"`
	Hidden  bool   `json:"hidden"`
}

// ViewAs fa vedere al master la mappa come la vede un giocatore; PlayerID
// vuoto torna alla vista completa.
type ViewAs struct {
	PlayerID string `json:"player_id"`
}

// MoveToken chiede di spostare un token in una casella.
type MoveToken struct {
	TokenID string `json:"token_id"`
	To      Pos    `json:"to"`
}

// Ack conferma l'intent con sequenza Ref.
type Ack struct {
	Ref uint64 `json:"ref"`
}

// Reject rifiuta l'intent con sequenza Ref (0 se non riferito a un intent).
type Reject struct {
	Ref    uint64 `json:"ref"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// Version nei messaggi H → C è la versione della vista del destinatario:
// cresce di uno a ogni messaggio che la cambia (EntityEnter/Update/Leave,
// VisionDelta, RevealChunks, Snapshot la reimposta). Un salto fa chiedere
// uno SnapshotRequest.

// EntityUpdate comunica lo stato nuovo di un token visibile.
type EntityUpdate struct {
	Version uint64 `json:"version"`
	Token   Token  `json:"token"`
}

// EntityEnter: un token entra nel campo visivo (o viene creato in vista).
type EntityEnter struct {
	Version uint64 `json:"version"`
	Token   Token  `json:"token"`
}

// EntityLeave: un token esce dal campo visivo (o viene nascosto).
type EntityLeave struct {
	Version uint64 `json:"version"`
	TokenID string `json:"token_id"`
}

// VisionDelta: caselle diventate visibili, non più visibili (restano
// esplorate) e dimenticate (richiuse dal master). Il terreno delle caselle
// scoperte per la prima volta arriva con RevealChunks.
type VisionDelta struct {
	Version   uint64 `json:"version"`
	Seen      Area   `json:"seen,omitempty"`
	Unseen    Area   `json:"unseen,omitempty"`
	Forgotten Area   `json:"forgotten,omitempty"`
}

// RevealChunks porta il terreno appena scoperto, o i bordi visibili che sono
// cambiati (una porta aperta o chiusa), raggruppato per chunk.
type RevealChunks struct {
	Version uint64  `json:"version"`
	Chunks  []Chunk `json:"chunks"`
}

// Chunk è la parte di un chunk ChunkSize×ChunkSize (indici X,Y) che il
// destinatario scopre o aggiorna: le caselle (Cells), quelle tra loro
// bloccate (Blocked) e i bordi non vuoti delle caselle (Edges). Un bordo
// elencato in Cleared è diventato vuoto.
type Chunk struct {
	X       int         `json:"x"`
	Y       int         `json:"y"`
	Cells   Area        `json:"cells,omitempty"`
	Blocked Area        `json:"blocked,omitempty"`
	Edges   []EdgeState `json:"edges,omitempty"`
	Cleared []EdgeRef   `json:"cleared,omitempty"`
}

// Snapshot è la vista completa (già filtrata) del destinatario: per un
// giocatore solo le caselle esplorate, con i bordi nell'ultimo stato visto e
// i token visibili; per il GM tutto. Explored comprende Visible.
type Snapshot struct {
	Version  uint64      `json:"version"`
	Width    int         `json:"width"`
	Height   int         `json:"height"`
	Visible  Area        `json:"visible,omitempty"`
	Explored Area        `json:"explored,omitempty"`
	Blocked  Area        `json:"blocked,omitempty"`
	Edges    []EdgeState `json:"edges,omitempty"`
	Tokens   []Token     `json:"tokens"`
	Revealed Area        `json:"revealed,omitempty"` // solo GM: caselle rivelate a mano
	ViewAs   string      `json:"view_as,omitempty"`  // solo GM: giocatore di cui mostra la vista
}

// SnapshotRequest chiede all'host uno Snapshot aggiornato.
type SnapshotRequest struct{}

// Ping è il keepalive; Pong ne riporta il Nonce.
type Ping struct {
	Nonce int64 `json:"nonce"`
}

// Pong risponde a un Ping.
type Pong struct {
	Nonce int64 `json:"nonce"`
}

func (Hello) Type() MsgType           { return TypeHello }
func (Welcome) Type() MsgType         { return TypeWelcome }
func (Intent) Type() MsgType          { return TypeIntent }
func (Ack) Type() MsgType             { return TypeAck }
func (Reject) Type() MsgType          { return TypeReject }
func (EntityUpdate) Type() MsgType    { return TypeEntityUpdate }
func (Snapshot) Type() MsgType        { return TypeSnapshot }
func (SnapshotRequest) Type() MsgType { return TypeSnapshotRequest }
func (Ping) Type() MsgType            { return TypePing }
func (Pong) Type() MsgType            { return TypePong }
func (VisionDelta) Type() MsgType     { return TypeVisionDelta }
func (RevealChunks) Type() MsgType    { return TypeRevealChunks }
func (EntityEnter) Type() MsgType     { return TypeEntityEnter }
func (EntityLeave) Type() MsgType     { return TypeEntityLeave }

// validate controlla i vincoli che il JSON da solo non esprime.
func (h Hello) validate() error {
	n := 0
	for _, v := range []string{h.Name, h.Ticket, h.Session} {
		if v != "" {
			n++
		}
	}
	switch {
	case n != 1:
		return fmt.Errorf("hello con %d credenziali invece di una: %w", n, ErrInvalid)
	case h.GMKey != "" && h.Name == "":
		return fmt.Errorf("chiave GM senza nome: %w", ErrInvalid)
	case len(h.Ticket) > MaxCredentialLen || len(h.Session) > MaxCredentialLen || len(h.GMKey) > MaxCredentialLen:
		return fmt.Errorf("credenziale troppo lunga: %w", ErrInvalid)
	}
	return nil
}

func (in Intent) validate() error {
	if in.actions() != 1 {
		return fmt.Errorf("intent con %d azioni invece di una: %w", in.actions(), ErrInvalid)
	}
	if in.RevealCells != nil {
		return checkAreas(in.RevealCells.Cells)
	}
	return nil
}

func (s Snapshot) validate() error {
	return checkAreas(s.Visible, s.Explored, s.Blocked, s.Revealed)
}

func (w Welcome) validate() error { return w.Snapshot.validate() }

func (d VisionDelta) validate() error { return checkAreas(d.Seen, d.Unseen, d.Forgotten) }

func (r RevealChunks) validate() error {
	var areas []Area
	for _, c := range r.Chunks {
		areas = append(areas, c.Cells, c.Blocked)
	}
	return checkAreas(areas...)
}

type validator interface{ validate() error }

// Encode mette msg in una busta con la sequenza data e la serializza.
func Encode(seq uint64, msg Message) ([]byte, error) {
	if msg == nil {
		return nil, fmt.Errorf("encode: %w", ErrInvalid)
	}
	p, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", msg.Type(), err)
	}
	b, err := json.Marshal(Envelope{Type: msg.Type(), Seq: seq, Payload: p})
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", msg.Type(), err)
	}
	return b, nil
}

// Decode legge una busta e ne restituisce sequenza e messaggio concreto
// (per valore, es. proto.Hello).
func Decode(data []byte) (uint64, Message, error) {
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return 0, nil, fmt.Errorf("decode busta: %w: %w", ErrInvalid, err)
	}
	var msg Message
	var err error
	switch env.Type {
	case TypeHello:
		msg, err = decodeAs[Hello](env.Payload)
	case TypeWelcome:
		msg, err = decodeAs[Welcome](env.Payload)
	case TypeIntent:
		msg, err = decodeAs[Intent](env.Payload)
	case TypeAck:
		msg, err = decodeAs[Ack](env.Payload)
	case TypeReject:
		msg, err = decodeAs[Reject](env.Payload)
	case TypeEntityUpdate:
		msg, err = decodeAs[EntityUpdate](env.Payload)
	case TypeSnapshot:
		msg, err = decodeAs[Snapshot](env.Payload)
	case TypeSnapshotRequest:
		msg, err = decodeAs[SnapshotRequest](env.Payload)
	case TypePing:
		msg, err = decodeAs[Ping](env.Payload)
	case TypePong:
		msg, err = decodeAs[Pong](env.Payload)
	case TypeVisionDelta:
		msg, err = decodeAs[VisionDelta](env.Payload)
	case TypeRevealChunks:
		msg, err = decodeAs[RevealChunks](env.Payload)
	case TypeEntityEnter:
		msg, err = decodeAs[EntityEnter](env.Payload)
	case TypeEntityLeave:
		msg, err = decodeAs[EntityLeave](env.Payload)
	default:
		return 0, nil, fmt.Errorf("decode %q: %w", env.Type, ErrUnknownType)
	}
	if v, ok := msg.(validator); ok && err == nil {
		err = v.validate()
	}
	if err != nil {
		return 0, nil, fmt.Errorf("decode %s: %w", env.Type, err)
	}
	return env.Seq, msg, nil
}

func decodeAs[T any](p json.RawMessage) (T, error) {
	var v T
	if len(p) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(p, &v); err != nil {
		return v, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return v, nil
}
