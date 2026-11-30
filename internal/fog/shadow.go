package fog

import "gdr/internal/world"

// scale è il numero di punti della griglia fine per lato di casella.
// Con 4 punti un muro sottile è spesso un quarto di casella e il vano di una
// porta aperta largo tre quarti; con 2 (griglia doppia) il vano sarebbe una
// feritoia di mezza casella, da cui si vede solo la fila dritta.
const scale = 4

// SightMap è la mappa degli ostacoli alla vista su una griglia fine di
// (scale·W+1)×(scale·H+1) punti, con k = scale:
//
//   - le linee dei bordi sono le righe e le colonne multiple di k;
//   - la casella (x,y) occupa i punti interni da k·x+1 a k·x+k-1 (in x e in y)
//     e il suo centro è il punto (k·x+k/2, k·y+k/2);
//   - il bordo verticale (lato ovest) di (x,y) è la colonna k·x tra le righe
//     k·y e k·y+k, spigoli compresi; quello orizzontale (lato nord) è la riga
//     k·y tra le colonne k·x e k·x+k.
//
// Sono opachi i bordi che bloccano la vista (muri, porte non aperte), con i
// loro spigoli, e le caselle bloccate per intero, bordi compresi. Così un
// muro di bordi è continuo e lo sguardo non passa tra due caselle bloccate in
// diagonale.
type SightMap struct {
	w, h   int // caselle
	gw, gh int // punti della griglia fine
	opaque []bool
	edge   []bool // punti opachi per un bordo (muro o porta non aperta)
}

// NewSightMap costruisce la mappa degli ostacoli dallo stato del mondo.
func NewSightMap(wd *world.World) *SightMap {
	w, h := wd.Size()
	s := &SightMap{w: w, h: h, gw: scale*w + 1, gh: scale*h + 1}
	s.opaque = make([]bool, s.gw*s.gh)
	s.edge = make([]bool, s.gw*s.gh)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !wd.Blocked(world.Pos{X: x, Y: y}) {
				continue
			}
			for gy := scale * y; gy <= scale*(y+1); gy++ {
				for gx := scale * x; gx <= scale*(x+1); gx++ {
					s.set(gx, gy)
				}
			}
		}
	}
	for _, e := range wd.Edges() {
		if !e.Edge.BlocksSight() {
			continue
		}
		x, y := scale*e.ID.X, scale*e.ID.Y
		for i := 0; i <= scale; i++ {
			gx, gy := x+i, y
			if e.ID.Vertical {
				gx, gy = x, y+i
			}
			s.set(gx, gy)
			s.edge[gy*s.gw+gx] = true
		}
	}
	return s
}

func (s *SightMap) set(gx, gy int) { s.opaque[gy*s.gw+gx] = true }

func (s *SightMap) in(gx, gy int) bool { return gx >= 0 && gy >= 0 && gx < s.gw && gy < s.gh }

// blocks dice se il punto ferma la vista; i punti fuori griglia la fermano.
func (s *SightMap) blocks(gx, gy int) bool { return !s.in(gx, gy) || s.opaque[gy*s.gw+gx] }

// inRadius dice se una casella a distanza (dx,dy) rientra nel raggio r.
// La soglia r²+r arrotonda il cerchio ed evita le punte isolate sugli assi.
func inRadius(dx, dy, r int) bool { return dx*dx+dy*dy <= r*r+r }

// FOV restituisce le caselle viste da un osservatore nella casella origin con
// raggio di visione radius. L'algoritmo è lo shadowcasting simmetrico (le
// caselle libere si vedono se il loro centro è nel cono di luce: se A vede B,
// B vede A) applicato alla griglia fine, così i muri sottili sui bordi
// fanno ombra come le caselle bloccate. Una casella bloccata è vista se lo è
// un punto di un suo lato (spigoli esclusi) su cui non c'è un muro o una porta
// chiusa: la faccia di un muro dice che lì c'è un muro, non cosa c'è dietro.
func (s *SightMap) FOV(origin world.Pos, radius int) *Bitset {
	out := NewBitset(s.w, s.h)
	if origin.X < 0 || origin.Y < 0 || origin.X >= s.w || origin.Y >= s.h || radius < 0 {
		return out
	}
	lit := make([]bool, s.gw*s.gh)
	ox, oy := center(origin.X), center(origin.Y)
	lit[oy*s.gw+ox] = true
	maxDepth := scale*radius + scale/2
	for q := 0; q < 4; q++ {
		sc := scanner{s: s, lit: lit, ox: ox, oy: oy, quadrant: q, maxDepth: maxDepth}
		sc.scan(1, frac{-1, 1}, frac{1, 1})
	}

	isLit := func(gx, gy int) bool { return s.in(gx, gy) && lit[gy*s.gw+gx] }
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			if !inRadius(x-origin.X, y-origin.Y, radius) {
				continue
			}
			seen := isLit(center(x), center(y))
			if !seen && s.blocks(center(x), center(y)) {
				seen = s.sideLit(lit, x, y)
			}
			if seen {
				out.Set(world.Pos{X: x, Y: y})
			}
		}
	}
	return out
}

// sideLit dice se è illuminato un lato della casella (x,y) senza bordi
// opachi: lati nord, sud, ovest, est, spigoli esclusi.
func (s *SightMap) sideLit(lit []bool, x, y int) bool {
	x0, y0 := scale*x, scale*y
	sides := [4][2]int{{x0, y0}, {x0, y0 + scale}, {x0, y0}, {x0 + scale, y0}}
	for i, o := range sides {
		vertical := i >= 2
		mx, my := o[0]+scale/2, o[1]
		if vertical {
			mx, my = o[0], o[1]+scale/2
		}
		if !s.in(mx, my) || s.edge[my*s.gw+mx] {
			continue
		}
		for j := 1; j < scale; j++ {
			gx, gy := o[0]+j, o[1]
			if vertical {
				gx, gy = o[0], o[1]+j
			}
			if lit[gy*s.gw+gx] {
				return true
			}
		}
	}
	return false
}

// center è la coordinata fine del centro della casella di indice i.
func center(i int) int { return scale*i + scale/2 }

// frac è una frazione n/d con d > 0.
type frac struct{ n, d int }

// floorDiv e ceilDiv dividono arrotondando verso -∞ e +∞ (b > 0).
func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

func ceilDiv(a, b int) int { return -floorDiv(-a, b) }

// scanner percorre un quadrante (nord, est, sud, ovest) riga per riga.
type scanner struct {
	s        *SightMap
	lit      []bool
	ox, oy   int
	quadrant int
	maxDepth int
}

// point converte (profondità, colonna) del quadrante in coordinate della
// griglia fine.
func (sc *scanner) point(depth, col int) (int, int) {
	switch sc.quadrant {
	case 0: // nord
		return sc.ox + col, sc.oy - depth
	case 1: // est
		return sc.ox + depth, sc.oy + col
	case 2: // sud
		return sc.ox + col, sc.oy + depth
	default: // ovest
		return sc.ox - depth, sc.oy + col
	}
}

func (sc *scanner) wall(depth, col int) bool {
	gx, gy := sc.point(depth, col)
	return sc.s.blocks(gx, gy)
}

func (sc *scanner) reveal(depth, col int) {
	if gx, gy := sc.point(depth, col); sc.s.in(gx, gy) {
		sc.lit[gy*sc.s.gw+gx] = true
	}
}

// scan illumina la riga depth tra le pendenze start e end e prosegue nelle
// righe successive, restringendo il cono dietro agli ostacoli.
func (sc *scanner) scan(depth int, start, end frac) {
	if depth > sc.maxDepth {
		return
	}
	// Colonne della riga: da round_ties_up(depth*start) a
	// round_ties_down(depth*end).
	minCol := floorDiv(2*depth*start.n+start.d, 2*start.d)
	maxCol := ceilDiv(2*depth*end.n-end.d, 2*end.d)
	prevWall, havePrev := false, false
	for col := minCol; col <= maxCol; col++ {
		wall := sc.wall(depth, col)
		symmetric := col*start.d >= depth*start.n && col*end.d <= depth*end.n
		if wall || symmetric {
			sc.reveal(depth, col)
		}
		slope := frac{2*col - 1, 2 * depth}
		if havePrev && prevWall && !wall {
			start = slope
		}
		if havePrev && !prevWall && wall {
			sc.scan(depth+1, start, slope)
		}
		prevWall, havePrev = wall, true
	}
	if havePrev && !prevWall {
		sc.scan(depth+1, start, end)
	}
}
