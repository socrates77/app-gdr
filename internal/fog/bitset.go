// Package fog calcola la nebbia di guerra: per ogni giocatore le caselle
// visibili ora (Visible) e quelle già esplorate (Explored), e le differenze
// rispetto all'ultimo calcolo. È logica pura: non conosce rete né UI.
package fog

import (
	"math/bits"

	"gdr/internal/world"
)

// Bitset è un insieme di caselle di una griglia W×H.
type Bitset struct {
	w, h  int
	words []uint64
}

// NewBitset crea un insieme vuoto per una griglia w×h.
func NewBitset(w, h int) *Bitset {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &Bitset{w: w, h: h, words: make([]uint64, (w*h+63)/64)}
}

// Size restituisce le dimensioni della griglia.
func (b *Bitset) Size() (int, int) { return b.w, b.h }

func (b *Bitset) index(p world.Pos) (int, bool) {
	if p.X < 0 || p.Y < 0 || p.X >= b.w || p.Y >= b.h {
		return 0, false
	}
	return p.Y*b.w + p.X, true
}

// Has dice se p è nell'insieme. Le caselle fuori griglia non lo sono mai.
func (b *Bitset) Has(p world.Pos) bool {
	i, ok := b.index(p)
	return ok && b.words[i/64]&(1<<(i%64)) != 0
}

// Set aggiunge p all'insieme (ignora le caselle fuori griglia).
func (b *Bitset) Set(p world.Pos) {
	if i, ok := b.index(p); ok {
		b.words[i/64] |= 1 << (i % 64)
	}
}

// Unset toglie p dall'insieme.
func (b *Bitset) Unset(p world.Pos) {
	if i, ok := b.index(p); ok {
		b.words[i/64] &^= 1 << (i % 64)
	}
}

// Fill aggiunge all'insieme tutte le caselle della griglia.
func (b *Bitset) Fill() {
	for i := range b.words {
		b.words[i] = ^uint64(0)
	}
	if r := (b.w * b.h) % 64; r != 0 {
		b.words[len(b.words)-1] = 1<<r - 1
	}
}

// SubsetOf dice se tutte le caselle di b sono anche in o (stesse dimensioni).
func (b *Bitset) SubsetOf(o *Bitset) bool {
	if b.w != o.w || b.h != o.h {
		return false
	}
	for i := range b.words {
		if b.words[i]&^o.words[i] != 0 {
			return false
		}
	}
	return true
}

// Clone restituisce una copia indipendente.
func (b *Bitset) Clone() *Bitset {
	c := &Bitset{w: b.w, h: b.h, words: make([]uint64, len(b.words))}
	copy(c.words, b.words)
	return c
}

// Or aggiunge a b tutte le caselle di o (stesse dimensioni).
func (b *Bitset) Or(o *Bitset) {
	for i := range b.words {
		b.words[i] |= o.words[i]
	}
}

// AndNot toglie da b tutte le caselle di o (stesse dimensioni).
func (b *Bitset) AndNot(o *Bitset) {
	for i := range b.words {
		b.words[i] &^= o.words[i]
	}
}

// Count restituisce il numero di caselle nell'insieme.
func (b *Bitset) Count() int {
	n := 0
	for _, w := range b.words {
		n += bits.OnesCount64(w)
	}
	return n
}

// Equal dice se i due insiemi coincidono.
func (b *Bitset) Equal(o *Bitset) bool {
	if b.w != o.w || b.h != o.h {
		return false
	}
	for i := range b.words {
		if b.words[i] != o.words[i] {
			return false
		}
	}
	return true
}

// Cells restituisce le caselle dell'insieme per righe (y, poi x).
func (b *Bitset) Cells() []world.Pos {
	var out []world.Pos
	for wi, w := range b.words {
		for w != 0 {
			i := wi*64 + bits.TrailingZeros64(w)
			out = append(out, world.Pos{X: i % b.w, Y: i / b.w})
			w &= w - 1
		}
	}
	return out
}

// minus restituisce le caselle di a che non sono in b, per righe.
func minus(a, b *Bitset) []world.Pos {
	d := a.Clone()
	d.AndNot(b)
	return d.Cells()
}
