package main

import (
	"fmt"

	"gdr/internal/world"
)

// demoMap è la mappa di prova della Fase 1 (20×15): '#' = cella bloccata,
// 'S' = punto in cui compaiono i token dei giocatori.
var demoMap = []string{
	"....................",
	"..S.......#.........",
	"..........#....##...",
	"..........#....##...",
	"..........#.........",
	"....................",
	"..........#.........",
	"###.####..#.........",
	"..........#....#....",
	"..........######..#.",
	"..................#.",
	"....##............#.",
	"....##.......####.#.",
	"..................#.",
	"....................",
}

// demoWorld costruisce il mondo di prova e restituisce il punto di spawn.
func demoWorld() (*world.World, world.Pos, error) {
	return parseMap(demoMap)
}

func parseMap(rows []string) (*world.World, world.Pos, error) {
	if len(rows) == 0 {
		return nil, world.Pos{}, fmt.Errorf("mappa vuota")
	}
	w, err := world.New(len(rows[0]), len(rows))
	if err != nil {
		return nil, world.Pos{}, fmt.Errorf("mappa di prova: %w", err)
	}
	var spawn world.Pos
	found := false
	for y, row := range rows {
		if len(row) != len(rows[0]) {
			return nil, world.Pos{}, fmt.Errorf("mappa di prova: riga %d lunga %d invece di %d", y, len(row), len(rows[0]))
		}
		for x, ch := range row {
			p := world.Pos{X: x, Y: y}
			switch ch {
			case '#':
				if err := w.SetBlocked(p, true); err != nil {
					return nil, world.Pos{}, fmt.Errorf("mappa di prova: %w", err)
				}
			case 'S':
				spawn, found = p, true
			case '.':
			default:
				return nil, world.Pos{}, fmt.Errorf("mappa di prova: carattere %q in %v", ch, p)
			}
		}
	}
	if !found {
		return nil, world.Pos{}, fmt.Errorf("mappa di prova: manca lo spawn 'S'")
	}
	return w, spawn, nil
}
