package main

import (
	"fmt"

	"gdr/internal/world"
)

// demoMap è la mappa di prova (20×15) nel formato di world.ParseMap: le
// caselle stanno nelle colonne e righe dispari, i bordi tra di loro.
// '#' casella bloccata, 'S' punto di partenza; '-' e '|' muri, 'd' porta
// chiusa, 'o' porta aperta, 'L' porta chiusa a chiave.
//
// Stanze: la sala di partenza in alto a sinistra (S); sotto, oltre una porta
// chiusa, una stanza con un tavolo; a est una stanza centrale e, oltre
// un'altra porta, una stanza lontana; in basso un salone con colonne,
// raggiungibile da ovest (porta aperta), dalla stanza centrale (porta
// chiusa) e da quella lontana (porta chiusa a chiave).
var demoMap = []string{
	"+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+",
	"|. . . . . . .|. . . . . . .|. . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . .|. . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . S . . . .d. . . . . . .|. . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . .d. . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . .|. . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . .|. . . . . .|",
	"+-+-+-+d+-+-+-+ + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . .|. . . . . .|",
	"+ + + + + + + +-+-+-+d+-+-+-+-+-+L+-+-+-+",
	"|. . . . . . .|. . . . . . . . . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . . . . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . # # . . .|. . . . . . . . . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .o. . . # # . . . . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . . . # . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . . . # . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . . . . . . . .|",
	"+ + + + + + + + + + + + + + + + + + + + +",
	"|. . . . . . .|. . . . . . . . . . . . .|",
	"+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+",
}

// demoWorld costruisce il mondo di prova e restituisce il punto di spawn.
func demoWorld() (*world.World, world.Pos, error) {
	w, spawns, err := world.ParseMap(demoMap)
	if err != nil {
		return nil, world.Pos{}, fmt.Errorf("mappa di prova: %w", err)
	}
	if len(spawns) == 0 {
		return nil, world.Pos{}, fmt.Errorf("mappa di prova: manca lo spawn 'S'")
	}
	return w, spawns[0], nil
}
