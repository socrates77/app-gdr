package fog

import (
	"math/rand"
	"testing"

	"gdr/internal/world"
)

func TestFOV(t *testing.T) {
	tests := []struct {
		name   string
		rows   []string
		radius int
		want   string
	}{
		{
			name: "colonna bloccata fa ombra",
			rows: []string{
				"+-+-+-+-+-+-+-+",
				"|S . . . . . .|",
				"+ + + + + + + +",
				"|. . . # . . .|",
				"+ + + + + + + +",
				"|. . . . . . .|",
				"+ + + + + + + +",
				"|. . . . . . .|",
				"+-+-+-+-+-+-+-+",
			},
			radius: 20,
			want: lines(
				"*******",
				"****...",
				"****...",
				"*****..",
			),
		},
		{
			name: "porta chiusa",
			rows: []string{
				"+-+-+-+-+-+-+-+",
				"|. . .|. . . .|",
				"+ + + + + + + +",
				"|. S .d. . . .|",
				"+ + + + + + + +",
				"|. . .|. . . .|",
				"+-+-+-+-+-+-+-+",
			},
			radius: 20,
			want: lines(
				"***....",
				"***....",
				"***....",
			),
		},
		{
			name: "porta chiusa a chiave",
			rows: []string{
				"+-+-+-+-+-+-+-+",
				"|. . .|. . . .|",
				"+ + + + + + + +",
				"|. S .L. . . .|",
				"+ + + + + + + +",
				"|. . .|. . . .|",
				"+-+-+-+-+-+-+-+",
			},
			radius: 20,
			want: lines(
				"***....",
				"***....",
				"***....",
			),
		},
		{
			name: "porta aperta: cono che si allarga",
			rows: []string{
				"+-+-+-+-+-+-+-+",
				"|. . .|. . . .|",
				"+ + + + + + + +",
				"|. S .o. . . .|",
				"+ + + + + + + +",
				"|. . .|. . . .|",
				"+-+-+-+-+-+-+-+",
			},
			radius: 20,
			want: lines(
				"***..**",
				"*******",
				"***..**",
			),
		},
		{
			name: "niente sguardo tra caselle bloccate in diagonale",
			rows: []string{
				"+-+-+-+-+-+",
				"|S . # . .|",
				"+ + + + + +",
				"|. # . . .|",
				"+ + + + + +",
				"|. . . . .|",
				"+-+-+-+-+-+",
			},
			radius: 20,
			want: lines(
				"***..",
				"**...",
				"*....",
			),
		},
		{
			name: "muro sottile su un lato",
			rows: []string{
				"+-+-+-+-+-+",
				"|. . . . .|",
				"+ + + + + +",
				"|. . S|. .|",
				"+ + + + + +",
				"|. . . . .|",
				"+-+-+-+-+-+",
			},
			radius: 20,
			want: lines(
				"***..",
				"***..",
				"***..",
			),
		},
		{
			name: "raggio",
			rows: []string{
				"+-+-+-+-+-+-+-+-+-+",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . S . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+ + + + + + + + + +",
				"|. . . . . . . . .|",
				"+-+-+-+-+-+-+-+-+-+",
			},
			radius: 3,
			want: lines(
				".........",
				"...***...",
				"..*****..",
				".*******.",
				".*******.",
				".*******.",
				"..*****..",
				"...***...",
				".........",
			),
		},
		{
			name: "raggio zero: solo la propria casella",
			rows: []string{
				"+-+-+-+",
				"|. S .|",
				"+-+-+-+",
			},
			radius: 0,
			want:   ".*.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, spawns := parse(t, tc.rows...)
			got := picture(NewSightMap(w).FOV(spawns[0], tc.radius))
			if got != tc.want {
				t.Errorf("visibili:\n%s\natteso:\n%s", got, tc.want)
			}
		})
	}
}

func TestFOVInvalidOrigin(t *testing.T) {
	w, _ := parse(t, "+-+-+", "|S .|", "+-+-+")
	sm := NewSightMap(w)
	for _, tc := range []struct {
		p world.Pos
		r int
	}{{world.Pos{X: -1, Y: 0}, 5}, {world.Pos{X: 2, Y: 0}, 5}, {world.Pos{X: 0, Y: 0}, -1}} {
		if n := sm.FOV(tc.p, tc.r).Count(); n != 0 {
			t.Errorf("FOV(%v, %d) = %d caselle, attese 0", tc.p, tc.r, n)
		}
	}
}

// randomWorld costruisce una mappa casuale con caselle bloccate, muri e
// porte in ogni stato.
func randomWorld(t *testing.T, rng *rand.Rand, w, h int) *world.World {
	t.Helper()
	wd, err := world.New(w, h)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if rng.Intn(10) == 0 {
				if err := wd.SetBlocked(world.Pos{X: x, Y: y}, true); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	kinds := []world.Edge{world.EdgeWall, world.EdgeDoorClosed, world.EdgeDoorOpen, world.EdgeDoorLocked}
	for i := 0; i < w*h/4; i++ {
		e := world.EdgeID{X: rng.Intn(w + 1), Y: rng.Intn(h + 1), Vertical: rng.Intn(2) == 0}
		if !wd.EdgeInBounds(e) {
			continue
		}
		if err := wd.SetEdge(e, kinds[rng.Intn(len(kinds))]); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

// Lo shadowcasting è simmetrico: se A vede B, B vede A (caselle libere).
func TestFOVSymmetric(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const w, h, radius = 12, 10, 6
	for trial := 0; trial < 30; trial++ {
		wd := randomWorld(t, rng, w, h)
		sm := NewSightMap(wd)
		var free []world.Pos
		fov := make(map[world.Pos]*Bitset)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				p := world.Pos{X: x, Y: y}
				if !wd.Blocked(p) {
					free = append(free, p)
					fov[p] = sm.FOV(p, radius)
				}
			}
		}
		for _, a := range free {
			if !fov[a].Has(a) {
				t.Fatalf("prova %d: %v non vede se stessa", trial, a)
			}
			for _, b := range free {
				if fov[a].Has(b) != fov[b].Has(a) {
					t.Fatalf("prova %d: %v vede %v = %v, il contrario = %v",
						trial, a, b, fov[a].Has(b), fov[b].Has(a))
				}
			}
		}
	}
}

// Due stanze chiuse da muri e porte non aperte non si vedono mai.
func TestFOVSealedRooms(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for trial := 0; trial < 20; trial++ {
		wd := randomWorld(t, rng, 10, 6)
		// Parete verticale continua in x=5, con porte chiuse a caso.
		for y := 0; y < 6; y++ {
			e := world.EdgeID{X: 5, Y: y, Vertical: true}
			kind := world.EdgeWall
			if rng.Intn(3) == 0 {
				kind = world.EdgeDoorClosed
			}
			if err := wd.SetEdge(e, kind); err != nil {
				t.Fatal(err)
			}
		}
		sm := NewSightMap(wd)
		for y := 0; y < 6; y++ {
			for x := 0; x < 5; x++ {
				vis := sm.FOV(world.Pos{X: x, Y: y}, 20)
				for _, p := range vis.Cells() {
					if p.X >= 5 {
						t.Fatalf("prova %d: da (%d,%d) si vede %v oltre la parete", trial, x, y, p)
					}
				}
			}
		}
	}
}

func BenchmarkFOV(b *testing.B) {
	rng := rand.New(rand.NewSource(3))
	wd := randomWorld(&testing.T{}, rng, 100, 100)
	sm := NewSightMap(wd)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sm.FOV(world.Pos{X: 50, Y: 50}, 12)
	}
}
