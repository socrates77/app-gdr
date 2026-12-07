package ui

import (
	"math"
	"sort"

	"gdr/internal/client"
	"gdr/internal/proto"
)

// Logica della vista senza dipendenze grafiche: camera (zoom e pan) e
// selezione dei token. Vive solo sul client e non tocca lo stato condiviso.

const (
	cellSize = 40.0 // lato di una casella a zoom 1, in pixel
	minZoom  = 0.25
	maxZoom  = 4.0
	zoomStep = 1.1 // fattore per scatto della rotella
)

// camera converte tra coordinate dello schermo e della mappa.
type camera struct {
	offX, offY float64 // posizione sullo schermo dell'angolo (0,0) della mappa
	zoom       float64
}

func newCamera() camera { return camera{zoom: 1} }

// cellPx è il lato di una casella sullo schermo.
func (c camera) cellPx() float64 { return cellSize * c.zoom }

// toScreen restituisce l'angolo in alto a sinistra della casella p.
func (c camera) toScreen(p proto.Pos) (float64, float64) {
	return c.offX + float64(p.X)*c.cellPx(), c.offY + float64(p.Y)*c.cellPx()
}

// toCell restituisce la casella sotto il punto (x,y) dello schermo.
func (c camera) toCell(x, y float64) proto.Pos {
	return proto.Pos{
		X: int(math.Floor((x - c.offX) / c.cellPx())),
		Y: int(math.Floor((y - c.offY) / c.cellPx())),
	}
}

// pan sposta la vista di (dx,dy) pixel.
func (c *camera) pan(dx, dy float64) {
	c.offX += dx
	c.offY += dy
}

// zoomAt cambia lo zoom di steps scatti tenendo fermo il punto (x,y).
func (c *camera) zoomAt(x, y, steps float64) {
	z := math.Min(maxZoom, math.Max(minZoom, c.zoom*math.Pow(zoomStep, steps)))
	// Il punto della mappa sotto il cursore resta sotto il cursore.
	mx, my := (x-c.offX)/c.zoom, (y-c.offY)/c.zoom
	c.zoom = z
	c.offX = x - mx*z
	c.offY = y - my*z
}

// center centra una mappa w×h caselle in uno schermo sw×sh pixel,
// scegliendo uno zoom che la faccia stare tutta.
func (c *camera) center(w, h int, sw, sh float64) {
	if w <= 0 || h <= 0 || sw <= 0 || sh <= 0 {
		return
	}
	z := math.Min(sw/(float64(w)*cellSize), sh/(float64(h)*cellSize)) * 0.9
	c.zoom = math.Min(maxZoom, math.Max(minZoom, z))
	c.offX = (sw - float64(w)*c.cellPx()) / 2
	c.offY = (sh - float64(h)*c.cellPx()) / 2
}

// selection gestisce il "clic sul token, poi clic sulla casella".
type selection struct {
	tokenID string // "" = nessun token selezionato
}

// click elabora un clic sulla casella p e restituisce, se c'è, il movimento
// da proporre all'host. hint è un messaggio per l'utente (può essere vuoto).
func (s *selection) click(st *client.State, p proto.Pos) (move *proto.MoveToken, hint string) {
	if !st.InBounds(p) {
		s.tokenID = ""
		return nil, ""
	}
	if t, ok := st.TokenAt(p); ok {
		switch {
		case t.ID == s.tokenID:
			s.tokenID = "" // secondo clic sullo stesso token: deseleziona
			return nil, ""
		case st.Controls(t.ID):
			s.tokenID = t.ID
			return nil, ""
		case s.tokenID == "":
			return nil, "Questo token non è tuo"
		}
		// Token altrui come destinazione: lascia decidere all'host.
	}
	if s.tokenID == "" {
		return nil, ""
	}
	if _, ok := st.Token(s.tokenID); !ok {
		s.tokenID = "" // token sparito (es. snapshot nuovo)
		return nil, ""
	}
	mv := &proto.MoveToken{TokenID: s.tokenID, To: p}
	s.tokenID = ""
	return mv, ""
}

// edgeTolerance è la distanza massima (in frazione di casella) dalla linea
// di un bordo entro cui un clic lo seleziona.
const edgeTolerance = 0.2

// edgeAt restituisce il bordo sotto il punto (x,y) dello schermo, se il
// punto è abbastanza vicino alla linea di un bordo.
func (c camera) edgeAt(x, y float64) (proto.EdgeRef, bool) {
	fx, fy := (x-c.offX)/c.cellPx(), (y-c.offY)/c.cellPx()
	cx, cy := math.Floor(fx), math.Floor(fy)
	dx, dy := fx-cx, fy-cy
	X, Y := int(cx), int(cy)
	best, ref := edgeTolerance, proto.EdgeRef{}
	found := false
	for _, cand := range []struct {
		d float64
		r proto.EdgeRef
	}{
		{dx, proto.EdgeRef{X: X, Y: Y, Vertical: true}},
		{1 - dx, proto.EdgeRef{X: X + 1, Y: Y, Vertical: true}},
		{dy, proto.EdgeRef{X: X, Y: Y}},
		{1 - dy, proto.EdgeRef{X: X, Y: Y + 1}},
	} {
		if cand.d < best {
			best, ref, found = cand.d, cand.r, true
		}
	}
	return ref, found
}

// doorOp è l'azione su una porta scelta da un clic.
type doorOp int

const (
	doorNone doorOp = iota
	doorOpen
	doorClose
	doorLock
)

// doorClick decide cosa fare cliccando sul bordo ref: aprire una porta
// chiusa, chiudere una aperta; con lockMod il GM chiude a chiave (o toglie
// la chiave, cioè chiude). hint è un messaggio per l'utente.
func doorClick(st *client.State, ref proto.EdgeRef, lockMod bool) (doorOp, string) {
	state, ok := st.Edge(ref)
	if !ok || !client.IsDoor(state) {
		return doorNone, ""
	}
	if lockMod {
		if !st.IsGM() {
			return doorNone, "Solo il master chiude a chiave"
		}
		if state == proto.EdgeDoorLocked {
			return doorClose, ""
		}
		return doorLock, ""
	}
	switch state {
	case proto.EdgeDoorOpen:
		return doorClose, ""
	case proto.EdgeDoorLocked:
		if !st.IsGM() {
			return doorNone, "La porta è chiusa a chiave"
		}
	}
	return doorOpen, ""
}

// brush raccoglie le caselle toccate da una pennellata del master.
type brush struct {
	cells map[proto.Pos]bool
}

// add aggiunge una casella (solo se dentro la mappa).
func (b *brush) add(st *client.State, p proto.Pos) {
	if !st.InBounds(p) {
		return
	}
	if b.cells == nil {
		b.cells = make(map[proto.Pos]bool)
	}
	b.cells[p] = true
}

// take restituisce le caselle raccolte, ordinate per righe, e svuota il
// pennello.
func (b *brush) take() []proto.Pos {
	out := make([]proto.Pos, 0, len(b.cells))
	for p := range b.cells {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Y != out[j].Y {
			return out[i].Y < out[j].Y
		}
		return out[i].X < out[j].X
	})
	b.cells = nil
	return out
}

// nextViewAs restituisce il prossimo giocatore per "vedi come" nel giro
// tutto → p1 → p2 → … → tutto.
func nextViewAs(players []string, cur string) string {
	if cur == "" {
		if len(players) == 0 {
			return ""
		}
		return players[0]
	}
	for i, p := range players {
		if p == cur && i+1 < len(players) {
			return players[i+1]
		}
	}
	return ""
}

// tokenLabel è la scritta sotto un token: il nome del giocatore, "PNG" per
// i token del master, l'ID del proprietario se il nome manca; "(n)" se è
// nascosto.
func tokenLabel(t proto.Token) string {
	label := t.Name
	switch {
	case t.OwnerID == "gm":
		label = "PNG"
	case label == "":
		label = t.OwnerID
	}
	if t.Hidden {
		label += " (n)"
	}
	return label
}
