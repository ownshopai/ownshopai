package main

import "testing"

func TestSlotByWords(t *testing.T) {
	slots := []Slot{{Label: "Saturday 10:00-12:00"}, {Label: "Saturday 14:00-16:00"}, {Label: "Monday 17:00-19:00"}}
	for _, c := range []struct {
		in   string
		want int
	}{
		{"saturday morning works for me", 1},
		{"Saturday afternoon please", 2},
		{"monday", 3},
		{"monday evening is fine", 3},
		{"2pm saturday", 2},
		{"saturday", 0},                      // two Saturday slots: ask
		{"are you open saturday morning?", 0}, // a question
		{"thanks", 0},
		{"sunday morning", 0},
	} {
		if got := slotByWords(c.in, slots); got != c.want {
			t.Errorf("%q: got %d want %d", c.in, got, c.want)
		}
	}
}
