package world

import (
	"errors"
	"fmt"
	"strings"
)

// ErrMapFormat indica una mappa testuale non valida.
var ErrMapFormat = errors.New("formato mappa non valido")

// ParseMap legge una mappa testuale a risoluzione doppia: una mappa W×H è
// fatta di 2H+1 righe da 2W+1 caratteri (le righe più corte sono completate
// con spazi). La casella (x,y) è il carattere in colonna 2x+1 della riga
// 2y+1; i bordi stanno tra le caselle e gli incroci nelle posizioni pari.
//
//	caselle:  '.' libera   '#' bloccata   'S' libera, punto di spawn
//	bordi:    ' ' nessuno  '-' o '|' muro  'd' porta chiusa
//	          'o' porta aperta  'L' porta chiusa a chiave
//	incroci:  ' ' o '+' (solo grafica)
//
// Esempio, due stanze 2×1 separate da una porta chiusa:
//
//	+-+-+-+-+
//	|S .d. .|
//	+-+-+-+-+
func ParseMap(rows []string) (*World, []Pos, error) {
	if len(rows) < 3 || len(rows)%2 == 0 {
		return nil, nil, fmt.Errorf("%w: servono 2H+1 righe, ce ne sono %d", ErrMapFormat, len(rows))
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len([]rune(r)))
	}
	if cols < 3 || cols%2 == 0 {
		return nil, nil, fmt.Errorf("%w: servono 2W+1 colonne, ce ne sono %d", ErrMapFormat, cols)
	}
	grid := make([][]rune, len(rows))
	for i, r := range rows {
		rr := []rune(r)
		grid[i] = append(rr, []rune(strings.Repeat(" ", cols-len(rr)))...)
	}
	w, err := New(cols/2, len(rows)/2)
	if err != nil {
		return nil, nil, fmt.Errorf("parse map: %w", err)
	}
	var spawns []Pos
	for r, line := range grid {
		for c, ch := range line {
			if err := parseCell(w, r, c, ch, &spawns); err != nil {
				return nil, nil, fmt.Errorf("%w: riga %d colonna %d: %w", ErrMapFormat, r+1, c+1, err)
			}
		}
	}
	return w, spawns, nil
}

func parseCell(w *World, r, c int, ch rune, spawns *[]Pos) error {
	switch {
	case r%2 == 1 && c%2 == 1: // casella
		p := Pos{X: c / 2, Y: r / 2}
		switch ch {
		case '.', ' ':
		case 'S':
			*spawns = append(*spawns, p)
		case '#':
			return w.SetBlocked(p, true)
		default:
			return fmt.Errorf("casella %q", ch)
		}
		return nil
	case r%2 == 0 && c%2 == 0: // incrocio
		if ch != ' ' && ch != '+' {
			return fmt.Errorf("incrocio %q", ch)
		}
		return nil
	default: // bordo
		var id EdgeID
		if r%2 == 1 { // tra due caselle della stessa riga: verticale
			id = EdgeID{X: c / 2, Y: r / 2, Vertical: true}
		} else {
			id = EdgeID{X: c / 2, Y: r / 2}
		}
		var e Edge
		switch ch {
		case ' ', '.':
			return nil
		case '-', '|':
			e = EdgeWall
		case 'd':
			e = EdgeDoorClosed
		case 'o':
			e = EdgeDoorOpen
		case 'L':
			e = EdgeDoorLocked
		default:
			return fmt.Errorf("bordo %q", ch)
		}
		return w.SetEdge(id, e)
	}
}
