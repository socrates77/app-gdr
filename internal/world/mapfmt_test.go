package world

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseMap(t *testing.T) {
	w, spawns, err := ParseMap([]string{
		"+-+-+-+-+",
		"|S .d#L.|",
		"+ +-+o+ +",
		"|. . .|.|",
		"+-+-+-+-+",
	})
	if err != nil {
		t.Fatal(err)
	}
	if x, y := w.Size(); x != 4 || y != 2 {
		t.Fatalf("dimensioni %dx%d, attese 4x2", x, y)
	}
	if !reflect.DeepEqual(spawns, []Pos{{0, 0}}) {
		t.Errorf("spawn = %v", spawns)
	}
	if !w.Blocked(Pos{2, 0}) || w.Blocked(Pos{1, 0}) {
		t.Error("celle bloccate sbagliate")
	}
	edges := []struct {
		id   EdgeID
		want Edge
	}{
		{EdgeID{X: 0, Y: 0, Vertical: true}, EdgeWall},       // perimetro ovest
		{EdgeID{X: 1, Y: 0, Vertical: true}, EdgeNone},       // tra S e .
		{EdgeID{X: 2, Y: 0, Vertical: true}, EdgeDoorClosed}, // 'd'
		{EdgeID{X: 3, Y: 0, Vertical: true}, EdgeDoorLocked}, // 'L'
		{EdgeID{X: 0, Y: 1}, EdgeNone},                       // ' ' sotto S
		{EdgeID{X: 1, Y: 1}, EdgeWall},                       // '-'
		{EdgeID{X: 2, Y: 1}, EdgeDoorOpen},                   // 'o'
		{EdgeID{X: 3, Y: 1, Vertical: true}, EdgeWall},       // '|' nella riga 4
		{EdgeID{X: 2, Y: 1, Vertical: true}, EdgeNone},
		{EdgeID{X: 3, Y: 2}, EdgeWall}, // perimetro sud
	}
	for _, e := range edges {
		if got := w.EdgeAt(e.id); got != e.want {
			t.Errorf("bordo %+v = %s, atteso %s", e.id, got, e.want)
		}
	}
}

func TestParseMapPadsShortRows(t *testing.T) {
	// Le righe corte (spazi finali tolti dall'editor) vengono completate.
	w, _, err := ParseMap([]string{"+-+-+", "|. .", "+-+-+"})
	if err != nil {
		t.Fatal(err)
	}
	if w.EdgeAt(EdgeID{X: 2, Y: 0, Vertical: true}) != EdgeNone {
		t.Error("il bordo mancante doveva essere vuoto")
	}
}

func TestParseMapErrors(t *testing.T) {
	tests := map[string][]string{
		"troppo poche righe":  {"+-+"},
		"righe pari":          {"+-+", "|.|", "+-+", "   "},
		"colonne pari":        {"+-+-", "|. |", "+-+-"},
		"casella sconosciuta": {"+-+", "|x|", "+-+"},
		"bordo sconosciuto":   {"+-+", "?.|", "+-+"},
		"incrocio sbagliato":  {"x-+", "|.|", "+-+"},
	}
	for name, rows := range tests {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseMap(rows); !errors.Is(err, ErrMapFormat) {
				t.Fatalf("errore = %v, atteso ErrMapFormat", err)
			}
		})
	}
}
