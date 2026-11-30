package ui

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image/color"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"gdr/internal/client"
	"gdr/internal/proto"
)

const toastDuration = 3 * time.Second

var (
	colBackground = color.RGBA{0x0c, 0x0c, 0x10, 0xff} // caselle mai viste
	colFloor      = color.RGBA{0xd8, 0xd2, 0xc4, 0xff}
	colFloorDim   = color.RGBA{0x7c, 0x78, 0x70, 0xff} // esplorata, non visibile
	colWall       = color.RGBA{0x3a, 0x36, 0x33, 0xff}
	colWallDim    = color.RGBA{0x2a, 0x27, 0x25, 0xff}
	colGrid       = color.RGBA{0x00, 0x00, 0x00, 0x40}
	colEdgeWall   = color.RGBA{0x20, 0x1c, 0x18, 0xff}
	colDoor       = color.RGBA{0x8b, 0x5a, 0x2b, 0xff}
	colDoorLocked = color.RGBA{0xb0, 0x30, 0x30, 0xff}
	colRevealed   = color.RGBA{0x30, 0x80, 0xff, 0x40}
	colBrush      = color.RGBA{0xff, 0xd7, 0x00, 0x60}
	colViewAsBg   = color.RGBA{0x20, 0x40, 0x90, 0xe0}
	colHover      = color.RGBA{0xff, 0xff, 0xff, 0x50}
	colSelected   = color.RGBA{0xff, 0xd7, 0x00, 0xff}
	colOwnRing    = color.RGBA{0xff, 0xff, 0xff, 0xff}
	colToastBg    = color.RGBA{0x80, 0x10, 0x10, 0xe0}
	colInfoBg     = color.RGBA{0x10, 0x10, 0x10, 0xc0}
	tokenPalette  = []color.RGBA{
		{0x1f, 0x77, 0xb4, 0xff}, {0x2c, 0xa0, 0x2c, 0xff}, {0xd6, 0x27, 0x28, 0xff},
		{0x94, 0x67, 0xbd, 0xff}, {0x8c, 0x56, 0x4b, 0xff}, {0xe3, 0x77, 0xc2, 0xff},
		{0x17, 0xbe, 0xcf, 0xff}, {0xbc, 0xbd, 0x22, 0xff},
	}
)

// Game è la finestra della mappa. Legge lo stato dal client e gli passa gli
// intent; zoom, pan e selezione restano locali.
type Game struct {
	ctx    context.Context
	c      *client.Client
	name   string
	cam    camera
	sel    selection
	tool   tool
	brush  brush
	known  map[string]bool // solo GM: giocatori visti, per "vedi come"
	toast  string
	until  time.Time
	sw, sh int
	placed bool // la camera è stata centrata sulla mappa
	lastMX int
	lastMY int
}

// tool è lo strumento attivo del master.
type tool int

const (
	toolSelect tool = iota // selezione e movimento, porte
	toolReveal             // pennello che rivela
	toolHide               // pennello che richiude
	toolNPC                // clic = nuovo PNG nascosto
)

func (t tool) String() string {
	switch t {
	case toolReveal:
		return "pennello: rivela"
	case toolHide:
		return "pennello: richiudi"
	case toolNPC:
		return "nuovo PNG"
	default:
		return "selezione"
	}
}

// Run apre la finestra e la tiene aperta finché l'utente non la chiude o ctx
// non viene annullato. Va chiamata dalla goroutine principale.
func Run(ctx context.Context, c *client.Client, name, title string) error {
	ebiten.SetWindowSize(1024, 768)
	ebiten.SetWindowTitle(title)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	g := &Game{ctx: ctx, c: c, name: name, cam: newCamera(), known: make(map[string]bool)}
	if err := ebiten.RunGame(g); err != nil && !errors.Is(err, ebiten.Termination) {
		return fmt.Errorf("ui: %w", err)
	}
	return nil
}

// Update gestisce eventi e input; Ebitengine la chiama 60 volte al secondo.
func (g *Game) Update() error {
	if g.ctx.Err() != nil {
		return ebiten.Termination
	}
	g.drainEvents()

	st := g.c.State()
	if !g.placed && st.Width > 0 && g.sw > 0 {
		g.cam.center(st.Width, st.Height, float64(g.sw), float64(g.sh))
		g.placed = true
	}

	mx, my := ebiten.CursorPosition()
	if _, wy := ebiten.Wheel(); wy != 0 {
		g.cam.zoomAt(float64(mx), float64(my), wy)
	}
	if ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight) &&
		!inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
		g.cam.pan(float64(mx-g.lastMX), float64(my-g.lastMY))
	}
	g.lastMX, g.lastMY = mx, my

	if st.IsGM() {
		g.gmKeys(st)
	}
	cell := g.cam.toCell(float64(mx), float64(my))
	switch g.tool {
	case toolReveal, toolHide:
		if ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
			g.brush.add(st, cell)
		}
		if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
			if cells := g.brush.take(); len(cells) > 0 {
				g.c.Reveal(cells, g.tool == toolHide)
			}
		}
	case toolNPC:
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && st.InBounds(cell) {
			g.c.CreateNPC(cell, 0, true)
		}
	default:
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
			g.click(st, float64(mx), float64(my))
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		g.sel.tokenID = ""
		g.tool = toolSelect
		g.brush.take()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyC) && st.Width > 0 {
		g.cam.center(st.Width, st.Height, float64(g.sw), float64(g.sh))
	}
	return nil
}

// click gestisce un clic sinistro in modalità selezione: prima le porte
// (vicino a un bordo), poi token e movimento.
func (g *Game) click(st *client.State, x, y float64) {
	if ref, ok := g.cam.edgeAt(x, y); ok {
		shift := ebiten.IsKeyPressed(ebiten.KeyShift)
		op, hint := doorClick(st, ref, shift)
		if hint != "" {
			g.showToast(hint)
		}
		switch op {
		case doorOpen:
			g.c.OpenDoor(ref)
		case doorClose:
			g.c.CloseDoor(ref)
		case doorLock:
			g.c.LockDoor(ref)
		}
		if op != doorNone || hint != "" {
			return
		}
	}
	mv, hint := g.sel.click(st, g.cam.toCell(x, y))
	if hint != "" {
		g.showToast(hint)
	}
	if mv != nil {
		g.c.Move(mv.TokenID, mv.To)
	}
}

// gmKeys gestisce i tasti degli strumenti del master.
func (g *Game) gmKeys(st *client.State) {
	if st.ViewAs == "" {
		for _, t := range st.Tokens() {
			if t.OwnerID != "gm" {
				g.known[t.OwnerID] = true
			}
		}
	}
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyR):
		g.tool = toolReveal
	case inpututil.IsKeyJustPressed(ebiten.KeyX):
		g.tool = toolHide
	case inpututil.IsKeyJustPressed(ebiten.KeyN):
		g.tool = toolNPC
	case inpututil.IsKeyJustPressed(ebiten.KeyS):
		g.tool = toolSelect
	case inpututil.IsKeyJustPressed(ebiten.KeyH):
		if t, ok := st.Token(g.sel.tokenID); ok {
			g.c.SetHidden(t.ID, !t.Hidden)
		} else {
			g.showToast("Seleziona prima un token")
		}
	case inpututil.IsKeyJustPressed(ebiten.KeyV):
		players := make([]string, 0, len(g.known))
		for p := range g.known {
			players = append(players, p)
		}
		sort.Strings(players)
		g.c.ViewAs(nextViewAs(players, st.ViewAs))
	}
}

func (g *Game) drainEvents() {
	for {
		select {
		case e := <-g.c.Events():
			switch e.Kind {
			case client.EventReject:
				g.showToast("Rifiutato: " + e.Reason)
			case client.EventDisconnected:
				g.showToast("Connessione persa, riprovo...")
			case client.EventConnected:
				g.toast = ""
			}
		default:
			return
		}
	}
}

func (g *Game) showToast(msg string) {
	g.toast = msg
	g.until = time.Now().Add(toastDuration)
}

// Draw disegna mappa, token e messaggi.
func (g *Game) Draw(screen *ebiten.Image) {
	screen.Fill(colBackground)
	st := g.c.State()
	px := float32(g.cam.cellPx())

	for y := 0; y < st.Height; y++ {
		for x := 0; x < st.Width; x++ {
			p := proto.Pos{X: x, Y: y}
			col, ok := cellColor(st.Vis(p), st.Blocked(p))
			if !ok {
				continue // mai vista: resta lo sfondo
			}
			sx, sy := g.cam.toScreen(p)
			vector.FillRect(screen, float32(sx), float32(sy), px, px, col, false)
			if st.Revealed(p) {
				vector.FillRect(screen, float32(sx), float32(sy), px, px, colRevealed, false)
			}
			if g.brush.cells[p] {
				vector.FillRect(screen, float32(sx), float32(sy), px, px, colBrush, false)
			}
		}
	}
	if st.Width > 0 {
		x0, y0 := g.cam.toScreen(proto.Pos{})
		x1, y1 := g.cam.toScreen(proto.Pos{X: st.Width, Y: st.Height})
		for x := 0; x <= st.Width; x++ {
			sx, _ := g.cam.toScreen(proto.Pos{X: x})
			vector.StrokeLine(screen, float32(sx), float32(y0), float32(sx), float32(y1), 1, colGrid, false)
		}
		for y := 0; y <= st.Height; y++ {
			_, sy := g.cam.toScreen(proto.Pos{Y: y})
			vector.StrokeLine(screen, float32(x0), float32(sy), float32(x1), float32(sy), 1, colGrid, false)
		}
	}

	g.drawEdges(screen, st)

	mx, my := ebiten.CursorPosition()
	if hover := g.cam.toCell(float64(mx), float64(my)); st.InBounds(hover) {
		sx, sy := g.cam.toScreen(hover)
		vector.FillRect(screen, float32(sx), float32(sy), px, px, colHover, false)
	}

	for _, t := range st.Tokens() {
		sx, sy := g.cam.toScreen(t.Pos)
		cx, cy, r := float32(sx)+px/2, float32(sy)+px/2, px*0.38
		col := ownerColor(t.OwnerID)
		if t.Hidden {
			col.A = 0x70 // nascosto ai giocatori (lo vedono il GM e il proprietario)
		}
		vector.FillCircle(screen, cx, cy, r, col, true)
		switch {
		case t.ID == g.sel.tokenID:
			vector.StrokeCircle(screen, cx, cy, r+2, 3, colSelected, true)
		case st.Controls(t.ID) && !st.IsGM():
			vector.StrokeCircle(screen, cx, cy, r, 2, colOwnRing, true)
		}
		if px >= 24 {
			label := t.OwnerID
			if t.OwnerID == "gm" {
				label = "PNG"
			}
			if t.Hidden {
				label += " (n)"
			}
			ebitenutil.DebugPrintAt(screen, label, int(sx)+2, int(sy)+int(px)-16)
		}
	}

	g.drawInfo(screen, st)
	if g.toast != "" && time.Now().Before(g.until) {
		w := len([]rune(g.toast))*6 + 16
		x := (g.sw - w) / 2
		vector.FillRect(screen, float32(x), float32(g.sh-48), float32(w), 28, colToastBg, false)
		ebitenutil.DebugPrintAt(screen, g.toast, x+8, g.sh-42)
	}
}

func (g *Game) drawInfo(screen *ebiten.Image, st *client.State) {
	status := "connesso"
	if !st.Connected {
		status = "NON CONNESSO"
	}
	role := "giocatore"
	if st.IsGM() {
		role = "GM"
	}
	line1 := fmt.Sprintf("%s (%s, %s) - %s - ping %d ms", g.name, role, st.PlayerID, status, st.RTT.Milliseconds())
	lines := []string{line1,
		"Clic: token / muovi / porta   Rotella: zoom   Destro: pan   C: centra   Esc: annulla"}
	if st.IsGM() {
		lines = append(lines,
			fmt.Sprintf("Strumento: %s   S selezione  R rivela  X richiudi  N nuovo PNG  H nascondi/mostra  V vedi come  Maiusc+clic: chiave", g.tool))
	}
	w := 0
	for _, l := range lines {
		w = max(w, len([]rune(l))*6+12)
	}
	vector.FillRect(screen, 0, 0, float32(w), float32(6+16*len(lines)), colInfoBg, false)
	for i, l := range lines {
		ebitenutil.DebugPrintAt(screen, l, 6, 4+16*i)
	}
	if st.ViewAs != "" {
		banner := fmt.Sprintf("VISTA DI %s  (V per cambiare)", st.ViewAs)
		bw := len([]rune(banner))*6 + 16
		vector.FillRect(screen, float32((g.sw-bw)/2), float32(10+16*len(lines)), float32(bw), 24, colViewAsBg, false)
		ebitenutil.DebugPrintAt(screen, banner, (g.sw-bw)/2+8, 14+16*len(lines))
	}
}

// cellColor è il colore di una casella secondo ciò che se ne sa; ok è falso
// per le caselle mai viste, che non si disegnano.
func cellColor(v client.Vis, blocked bool) (color.RGBA, bool) {
	switch {
	case v == client.VisVisible && blocked:
		return colWall, true
	case v == client.VisVisible:
		return colFloor, true
	case v == client.VisExplored && blocked:
		return colWallDim, true
	case v == client.VisExplored:
		return colFloorDim, true
	default:
		return color.RGBA{}, false
	}
}

// drawEdges disegna muri e porte noti sui bordi delle caselle.
func (g *Game) drawEdges(screen *ebiten.Image, st *client.State) {
	px := g.cam.cellPx()
	thick := float32(max(3, px*0.12))
	for _, e := range st.Edges() {
		x0, y0 := g.cam.toScreen(proto.Pos{X: e.X, Y: e.Y})
		x1, y1 := x0+px, y0 // orizzontale: lato nord
		if e.Vertical {
			x1, y1 = x0, y0+px
		}
		switch e.State {
		case proto.EdgeWall:
			vector.StrokeLine(screen, float32(x0), float32(y0), float32(x1), float32(y1), thick, colEdgeWall, true)
		case proto.EdgeDoorOpen:
			// Solo gli stipiti: il vano è libero.
			dx, dy := (x1-x0)*0.2, (y1-y0)*0.2
			vector.StrokeLine(screen, float32(x0), float32(y0), float32(x0+dx), float32(y0+dy), thick, colDoor, true)
			vector.StrokeLine(screen, float32(x1-dx), float32(y1-dy), float32(x1), float32(y1), thick, colDoor, true)
		default:
			col := colDoor
			if e.State == proto.EdgeDoorLocked {
				col = colDoorLocked
			}
			vector.StrokeLine(screen, float32(x0), float32(y0), float32(x1), float32(y1), thick*1.6, col, true)
		}
	}
}

// Layout usa la dimensione reale della finestra.
func (g *Game) Layout(outsideWidth, outsideHeight int) (int, int) {
	g.sw, g.sh = outsideWidth, outsideHeight
	return outsideWidth, outsideHeight
}

// ownerColor assegna a ogni proprietario un colore stabile: i giocatori
// "pN" prendono i colori in ordine, gli altri ID un colore dal loro hash.
func ownerColor(owner string) color.RGBA {
	if n, err := strconv.Atoi(strings.TrimPrefix(owner, "p")); err == nil && strings.HasPrefix(owner, "p") && n > 0 {
		return tokenPalette[(n-1)%len(tokenPalette)]
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(owner))
	return tokenPalette[h.Sum32()%uint32(len(tokenPalette))]
}
