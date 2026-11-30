package fog

import (
	"reflect"
	"testing"

	"gdr/internal/world"
)

func TestBitset(t *testing.T) {
	b := NewBitset(70, 3) // più di una parola da 64 bit per riga
	cells := []world.Pos{{X: 69, Y: 0}, {X: 0, Y: 1}, {X: 3, Y: 0}, {X: 65, Y: 2}}
	for _, p := range cells {
		b.Set(p)
	}
	b.Set(world.Pos{X: 70, Y: 0}) // fuori griglia: ignorata
	b.Set(world.Pos{X: -1, Y: 1})
	if b.Count() != 4 {
		t.Fatalf("Count = %d", b.Count())
	}
	want := []world.Pos{{X: 3, Y: 0}, {X: 69, Y: 0}, {X: 0, Y: 1}, {X: 65, Y: 2}}
	if got := b.Cells(); !reflect.DeepEqual(got, want) {
		t.Errorf("Cells = %v", got)
	}
	if b.Has(world.Pos{X: 70, Y: 0}) || !b.Has(world.Pos{X: 69, Y: 0}) {
		t.Error("Has sbagliato")
	}

	c := b.Clone()
	c.Unset(world.Pos{X: 3, Y: 0})
	if !b.Has(world.Pos{X: 3, Y: 0}) || c.Has(world.Pos{X: 3, Y: 0}) || b.Equal(c) {
		t.Error("la copia non è indipendente")
	}
	if got := minus(b, c); !reflect.DeepEqual(got, []world.Pos{{X: 3, Y: 0}}) {
		t.Errorf("b - c = %v", got)
	}
	c.Or(b)
	if !c.Equal(b) {
		t.Error("Or sbagliato")
	}
	c.AndNot(b)
	if c.Count() != 0 || c.Cells() != nil {
		t.Error("AndNot sbagliato")
	}
	if NewBitset(3, 3).Equal(NewBitset(9, 1)) {
		t.Error("dimensioni diverse non sono uguali")
	}
	if NewBitset(-1, 2).Count() != 0 {
		t.Error("dimensioni negative")
	}
}

func TestBitsetFillSubset(t *testing.T) {
	for _, size := range [][2]int{{8, 8}, {70, 3}, {1, 1}} {
		b := NewBitset(size[0], size[1])
		b.Fill()
		if b.Count() != size[0]*size[1] {
			t.Errorf("%v: Fill = %d caselle", size, b.Count())
		}
		e := NewBitset(size[0], size[1])
		e.Set(world.Pos{X: 0, Y: 0})
		if !e.SubsetOf(b) || b.SubsetOf(e) && size != [2]int{1, 1} {
			t.Errorf("%v: SubsetOf sbagliato", size)
		}
	}
	if NewBitset(2, 2).SubsetOf(NewBitset(4, 1)) {
		t.Error("dimensioni diverse")
	}
}
