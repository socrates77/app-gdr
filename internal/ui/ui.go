package ui

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image/color"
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
	colBackground = color.RGBA{0x1e, 0x1e, 0x24, 0xff}
	colFloor      = color.RGBA{0xd8, 0xd2, 0xc4, 0xff}
	colWall       = color.RGBA{0x3a, 0x36, 0x33, 0xff}
	colGrid       = color.RGBA{0x00, 0x00, 0x00, 0x40}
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
	toast  string
	until  time.Time
	sw, sh int
	placed bool // la camera è stata centrata sulla mappa
	lastMX int
	lastMY int
}

// Run apre la finestra e la tiene aperta finché l'utente non la chiude o ctx
// non viene annullato. Va chiamata dalla goroutine principale.
func Run(ctx context.Context, c *client.Client, name, title string) error {
	ebiten.SetWindowSize(1024, 768)
	ebiten.SetWindowTitle(title)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	g := &Game{ctx: ctx, c: c, name: name, cam: newCamera()}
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

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		mv, hint := g.sel.click(st, g.cam.toCell(float64(mx), float64(my)))
		if hint != "" {
			g.showToast(hint)
		}
		if mv != nil {
			g.c.Move(mv.TokenID, mv.To)
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		g.sel.tokenID = ""
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyC) && st.Width > 0 {
		g.cam.center(st.Width, st.Height, float64(g.sw), float64(g.sh))
	}
	return nil
}

func (g *Game) drainEvents() {
	for {
		select {
		case e := <-g.c.Events():
			switch e.Kind {
			case client.EventReject:
				g.showToast("Movimento rifiutato: " + e.Reason)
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
			sx, sy := g.cam.toScreen(p)
			col := colFloor
			if st.Blocked(p) {
				col = colWall
			}
			vector.FillRect(screen, float32(sx), float32(sy), px, px, col, false)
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

	mx, my := ebiten.CursorPosition()
	if hover := g.cam.toCell(float64(mx), float64(my)); st.InBounds(hover) {
		sx, sy := g.cam.toScreen(hover)
		vector.FillRect(screen, float32(sx), float32(sy), px, px, colHover, false)
	}

	for _, t := range st.Tokens() {
		sx, sy := g.cam.toScreen(t.Pos)
		cx, cy, r := float32(sx)+px/2, float32(sy)+px/2, px*0.38
		vector.FillCircle(screen, cx, cy, r, ownerColor(t.OwnerID), true)
		switch {
		case t.ID == g.sel.tokenID:
			vector.StrokeCircle(screen, cx, cy, r+2, 3, colSelected, true)
		case st.Controls(t.ID) && !st.IsGM():
			vector.StrokeCircle(screen, cx, cy, r, 2, colOwnRing, true)
		}
		if px >= 24 {
			ebitenutil.DebugPrintAt(screen, t.OwnerID, int(sx)+2, int(sy)+int(px)-16)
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
	line2 := "Clic: seleziona token / muovi   Rotella: zoom   Destro: pan   C: centra   Esc: annulla"
	w := max(len([]rune(line1)), len([]rune(line2)))*6 + 12
	vector.FillRect(screen, 0, 0, float32(w), 38, colInfoBg, false)
	ebitenutil.DebugPrintAt(screen, line1, 6, 4)
	ebitenutil.DebugPrintAt(screen, line2, 6, 20)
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
