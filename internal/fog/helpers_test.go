package fog

import (
	"strings"
	"testing"

	"gdr/internal/world"
)

// parse costruisce un mondo dalla mappa testuale di world.ParseMap e
// restituisce anche i punti di partenza ('S').
func parse(t *testing.T, rows ...string) (*world.World, []world.Pos) {
	t.Helper()
	w, spawns, err := world.ParseMap(rows)
	if err != nil {
		t.Fatal(err)
	}
	return w, spawns
}

// picture disegna un insieme di caselle: '*' dentro, '.' fuori.
func picture(b *Bitset) string {
	w, h := b.Size()
	var sb strings.Builder
	for y := 0; y < h; y++ {
		if y > 0 {
			sb.WriteByte('\n')
		}
		for x := 0; x < w; x++ {
			if b.Has(world.Pos{X: x, Y: y}) {
				sb.WriteByte('*')
			} else {
				sb.WriteByte('.')
			}
		}
	}
	return sb.String()
}

func lines(rows ...string) string { return strings.Join(rows, "\n") }
