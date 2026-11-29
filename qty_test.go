package main

import (
	"strings"
	"testing"
)

func TestBuyWords(t *testing.T) {
	n, w, ok := buyWords("I want 2 jars of coconut oil")
	if !ok || n != 2 || strings.Join(w, " ") != "coconut oil" {
		t.Fatalf("%d %v %v", n, w, ok)
	}
	if _, _, ok := buyWords("do you have 2 jars of honey?"); ok {
		t.Fatal("a question is not an order")
	}
}

func TestTextQty(t *testing.T) {
	cases := map[string]int{
		"I want 2 jars of honey": 2, "two bottles of coconut oil please": 2, "a couple of packs of millet flour": 2,
		"3 x raw honey": 3, "half a dozen eggs": 6, "a dozen eggs": 12, "add 2 raw honey 500g": 2, "1kg rice": 1,
		"give me a jar of honey": 1, "four packets": 4, "Raw honey 500g, 3 please": 3, "twelve tins": 12,
	}
	for in, want := range cases {
		if got, ok := textQty(in); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"do you have honey", "raw honey 500g", "2 honey and 1 oil", "honey 250 ml"} {
		if got, ok := textQty(in); ok {
			t.Errorf("%q: got %d, want none", in, got)
		}
	}
}
