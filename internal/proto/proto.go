package proto

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Version è la versione del protocollo; il client la manda nell'Hello.
const Version = 1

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
	CodeVersion     = "protocol_version"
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

// Token è lo stato di un token come lo vede il destinatario.
type Token struct {
	ID      string `json:"id"`
	OwnerID string `json:"owner_id"`
	Pos     Pos    `json:"pos"`
	Speed   int    `json:"speed"`
}

// Hello apre la sessione. In Fase 1 contiene solo il nome; GMKey è la
// chiave casuale che l'host consegna alla propria UI per il ruolo GM.
type Hello struct {
	Proto int    `json:"proto"`
	Name  string `json:"name"`
	GMKey string `json:"gm_key,omitempty"`
}

// Welcome conferma l'ingresso e porta lo snapshot iniziale.
type Welcome struct {
	PlayerID string   `json:"player_id"`
	Role     string   `json:"role"`
	Tokens   []string `json:"tokens"` // token controllati dal giocatore
	Snapshot Snapshot `json:"snapshot"`
}

// Intent è un'azione proposta dal client. Deve avere esattamente un'azione.
type Intent struct {
	MoveToken *MoveToken `json:"move_token,omitempty"`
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

// EntityUpdate comunica lo stato nuovo di un token e la versione del mondo
// dopo la modifica.
type EntityUpdate struct {
	Version uint64 `json:"version"`
	Token   Token  `json:"token"`
}

// Snapshot è la vista completa (già filtrata) dello stato condiviso.
type Snapshot struct {
	Version uint64  `json:"version"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Blocked []Pos   `json:"blocked"`
	Tokens  []Token `json:"tokens"`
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
		var in Intent
		in, err = decodeAs[Intent](env.Payload)
		if err == nil && in.MoveToken == nil {
			err = fmt.Errorf("intent senza azione: %w", ErrInvalid)
		}
		msg = in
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
	default:
		return 0, nil, fmt.Errorf("decode %q: %w", env.Type, ErrUnknownType)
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
