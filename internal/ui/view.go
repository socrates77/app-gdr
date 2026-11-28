package ui

import (
	"math"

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
