package proto

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Limiti delle aree ricevute: proteggono chi decodifica da messaggi che si
// espandono in milioni di caselle.
const (
	MaxRun       = 4096    // caselle per tratto
	MaxAreaCells = 1 << 20 // caselle per messaggio
)

// Run è un tratto orizzontale di N caselle a partire da (X,Y). Sul filo è un
// array [x, y, n].
type Run struct {
	X, Y, N int
}

// MarshalJSON scrive il tratto come [x, y, n].
func (r Run) MarshalJSON() ([]byte, error) {
	return json.Marshal([3]int{r.X, r.Y, r.N})
}

// UnmarshalJSON legge [x, y, n] e controlla i limiti.
func (r *Run) UnmarshalJSON(b []byte) error {
	var a [3]int
	if err := json.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("tratto: %w", err)
	}
	if a[0] < 0 || a[1] < 0 || a[2] < 1 || a[2] > MaxRun {
		return fmt.Errorf("tratto %v: %w", a, ErrInvalid)
	}
	*r = Run{X: a[0], Y: a[1], N: a[2]}
	return nil
}

// Area è un insieme di caselle codificato a tratti orizzontali, compatto per
// le zone contigue (stanze, corridoi).
type Area []Run

// AreaOf costruisce un'area dalle caselle date (in qualunque ordine, anche
// ripetute). Le caselle con coordinate negative sono ignorate.
func AreaOf(cells []Pos) Area {
	ps := make([]Pos, 0, len(cells))
	for _, p := range cells {
		if p.X >= 0 && p.Y >= 0 {
			ps = append(ps, p)
		}
	}
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Y != ps[j].Y {
			return ps[i].Y < ps[j].Y
		}
		return ps[i].X < ps[j].X
	})
	var out Area
	for _, p := range ps {
		if n := len(out); n > 0 {
			last := &out[n-1]
			if last.Y == p.Y && p.X < last.X+last.N {
				continue // ripetuta
			}
			if last.Y == p.Y && p.X == last.X+last.N && last.N < MaxRun {
				last.N++
				continue
			}
		}
		out = append(out, Run{X: p.X, Y: p.Y, N: 1})
	}
	return out
}

// Cells restituisce le caselle dell'area, tratto per tratto.
func (a Area) Cells() []Pos {
	var out []Pos
	for _, r := range a {
		for i := 0; i < r.N; i++ {
			out = append(out, Pos{X: r.X + i, Y: r.Y})
		}
	}
	return out
}

// Len restituisce il numero di caselle dell'area (contando le ripetute).
func (a Area) Len() int {
	n := 0
	for _, r := range a {
		n += r.N
	}
	return n
}

// checkAreas verifica che le aree di un messaggio non superino insieme
// MaxAreaCells caselle.
func checkAreas(areas ...Area) error {
	n := 0
	for _, a := range areas {
		n += a.Len()
		if n > MaxAreaCells {
			return fmt.Errorf("aree con più di %d caselle: %w", MaxAreaCells, ErrInvalid)
		}
	}
	return nil
}
