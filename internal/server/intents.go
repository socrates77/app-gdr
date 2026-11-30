package server

import (
	"errors"
	"fmt"

	"gdr/internal/proto"
	"gdr/internal/world"
)

// Errori del server per gli intent, tradotti da rejectFor. Le risposte ai
// giocatori non devono rivelare cosa c'è dove non vedono: per questo alcuni
// rifiuti del mondo sono sostituiti da motivi generici.
var (
	errNoAction     = errors.New("intent senza azione")
	errBadEdge      = errors.New("bordo fuori dalla mappa")
	errNotExplored  = errors.New("casella non esplorata")
	errCannotMove   = errors.New("movimento non possibile")
	errNotYours     = errors.New("il token non è tuo")
	errUnknownDoor  = errors.New("lì non conosci una porta")
	errNoSuchPlayer = errors.New("giocatore sconosciuto")
)

func (s *Server) handleIntent(c *conn, seq uint64, in proto.Intent) {
	var err error
	switch {
	case in.MoveToken != nil:
		err = s.move(c, *in.MoveToken)
	case in.OpenDoor != nil:
		err = s.door(c, in.OpenDoor.Edge, world.EdgeDoorOpen)
	case in.CloseDoor != nil:
		err = s.door(c, in.CloseDoor.Edge, world.EdgeDoorClosed)
	case in.LockDoor != nil:
		err = s.door(c, in.LockDoor.Edge, world.EdgeDoorLocked)
	case in.RevealCells != nil:
		err = s.reveal(c, *in.RevealCells)
	case in.CreateToken != nil:
		err = s.createToken(c, *in.CreateToken)
	case in.SetHidden != nil:
		_, err = s.w.SetHidden(c.player, world.TokenID(in.SetHidden.TokenID), in.SetHidden.Hidden)
	case in.ViewAs != nil:
		err = s.viewAs(c, world.PlayerID(in.ViewAs.PlayerID))
	default:
		err = errNoAction
	}
	if err != nil {
		code, reason := rejectFor(err)
		s.log.Debug("intent rifiutato", "player", c.player, "code", code, "err", err)
		s.send(c, proto.Reject{Ref: seq, Code: code, Reason: reason})
		return
	}
	if in.ViewAs == nil {
		s.sync()
	}
	if in.RevealCells != nil {
		s.refreshGMs()
	}
	s.send(c, proto.Ack{Ref: seq})
}

func (s *Server) move(c *conn, mv proto.MoveToken) error {
	id := world.TokenID(mv.TokenID)
	dest := world.Pos{X: mv.To.X, Y: mv.To.Y}
	if c.role != world.RoleGM {
		// Stessa risposta per i token altrui e per quelli che non esistono
		// (o che il giocatore non vede): l'ID non rivela niente.
		if t, ok := s.w.Token(id); !ok || t.OwnerID != c.player {
			return errNotYours
		}
		if !s.fog.KnowsCell(c.player, dest) {
			return errNotExplored
		}
	}
	_, err := s.w.ApplyMove(c.player, id, dest)
	if err != nil && c.role != world.RoleGM && errors.Is(err, world.ErrOccupied) && !s.occupantVisible(c.player, dest) {
		return errCannotMove
	}
	return err
}

// occupantVisible dice se il giocatore vede il token che occupa p.
func (s *Server) occupantVisible(pid world.PlayerID, p world.Pos) bool {
	for _, t := range s.w.Tokens() {
		if t.Pos == p && s.fog.CanSeeToken(pid, t) {
			return true
		}
	}
	return false
}

func (s *Server) door(c *conn, ref proto.EdgeRef, want world.Edge) error {
	id := world.EdgeID{X: ref.X, Y: ref.Y, Vertical: ref.Vertical}
	if !s.w.EdgeInBounds(id) {
		return errBadEdge
	}
	if c.role != world.RoleGM {
		// Il giocatore agisce solo sulle porte che conosce: così la risposta
		// non rivela porte mai viste.
		if e, ok := s.fog.KnownEdges(c.player)[id]; !ok || !e.IsDoor() {
			return errUnknownDoor
		}
	}
	return s.w.SetDoor(c.player, id, want)
}

func (s *Server) reveal(c *conn, rc proto.RevealCells) error {
	if c.role != world.RoleGM {
		return world.ErrGMOnly
	}
	cells := make([]world.Pos, 0, rc.Cells.Len())
	for _, p := range rc.Cells.Cells() {
		if wp := (world.Pos{X: p.X, Y: p.Y}); s.w.InBounds(wp) {
			cells = append(cells, wp)
		}
	}
	if rc.Hide {
		s.fog.Hide(cells)
	} else {
		s.fog.Reveal(cells)
	}
	return nil
}

// refreshGMs manda uno snapshot alle UI del master con la vista completa,
// che mostrano le caselle rivelate a mano.
func (s *Server) refreshGMs() {
	for c := range s.conns {
		if c.role == world.RoleGM && c.viewAs == "" {
			s.send(c, s.snapshotFor(c))
		}
	}
}

func (s *Server) createToken(c *conn, ct proto.CreateToken) error {
	speed := ct.Speed
	if speed == 0 {
		speed = s.cfg.TokenSpeed
	}
	if speed < 0 {
		return world.ErrInvalidSpeed
	}
	_, err := s.w.SpawnNPC(c.player, world.Pos{X: ct.Pos.X, Y: ct.Pos.Y}, speed, ct.Vision, ct.Hidden)
	return err
}

func (s *Server) viewAs(c *conn, pid world.PlayerID) error {
	if c.role != world.RoleGM {
		return world.ErrGMOnly
	}
	if pid != "" {
		if role, ok := s.w.PlayerRole(pid); !ok || role != world.RolePlayer {
			return fmt.Errorf("vedi come %q: %w", pid, errNoSuchPlayer)
		}
	}
	c.viewAs = pid
	s.send(c, s.snapshotFor(c))
	return nil
}

var rejectCodes = []struct {
	err  error
	code string
}{
	{world.ErrNotOwner, proto.CodeNotAllowed},
	{world.ErrUnknownPlayer, proto.CodeNotAllowed},
	{errNotYours, proto.CodeNotAllowed},
	{world.ErrUnknownToken, proto.CodeUnknown},
	{world.ErrOutOfBounds, proto.CodeOutOfBounds},
	{world.ErrBlocked, proto.CodeBlocked},
	{world.ErrOccupied, proto.CodeOccupied},
	{world.ErrSamePosition, proto.CodeSamePos},
	{world.ErrUnreachable, proto.CodeUnreachable},
	{errNotExplored, proto.CodeUnreachable},
	{errCannotMove, proto.CodeUnreachable},
	{world.ErrTooFar, proto.CodeTooFar},
	{world.ErrGMOnly, proto.CodeGMOnly},
	{world.ErrNoDoor, proto.CodeNoDoor},
	{errUnknownDoor, proto.CodeNoDoor},
	{world.ErrLocked, proto.CodeLocked},
	{world.ErrNotAdjacent, proto.CodeNotAdjacent},
	{world.ErrSameState, proto.CodeSameState},
	{errNoSuchPlayer, proto.CodeUnknownUser},
	{errNoAction, proto.CodeBadRequest},
	{errBadEdge, proto.CodeBadRequest},
	{world.ErrInvalidEdge, proto.CodeBadRequest},
	{world.ErrInvalidSpeed, proto.CodeBadRequest},
	{world.ErrInvalidVision, proto.CodeBadRequest},
}

// rejectFor traduce un errore in codice e motivo per il client. Il motivo è
// il testo dell'errore noto, mai quello completo (che può contenere ID).
func rejectFor(err error) (string, string) {
	for _, rc := range rejectCodes {
		if errors.Is(err, rc.err) {
			return rc.code, rc.err.Error()
		}
	}
	return proto.CodeInternal, "errore interno"
}
