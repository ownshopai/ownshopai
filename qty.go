package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Quantity words in the customer's own message: "2 jars of honey", "two bottles", "a couple of packs",
// "half a dozen eggs". The small model sometimes turns these into 1, so the text decides when it holds
// exactly one quantity. Pack sizes ("500g", "250 ml", "1 litre") are not quantities.

var qtyWords = map[string]int{"one": 1, "a": 1, "an": 1, "single": 1, "two": 2, "couple": 2, "pair": 2, "three": 3, "four": 4,
	"five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "dozen": 12,
	"fifteen": 15, "twenty": 20}

var (
	qtyTok = regexp.MustCompile(`[a-z]+|\d+(?:[.,]\d+)?`)
	sizeU  = map[string]bool{"g": true, "gm": true, "gms": true, "gram": true, "grams": true, "ml": true, "l": true, "ltr": true, "litre": true, "liter": true, "litres": true, "liters": true, "mg": true, "cl": true, "oz": true}
	countU = map[string]bool{"jar": true, "jars": true, "pack": true, "packs": true, "packet": true, "packets": true, "bottle": true, "bottles": true, "box": true, "boxes": true, "bag": true, "bags": true, "tin": true, "tins": true, "can": true, "cans": true, "piece": true, "pieces": true, "pcs": true, "pc": true, "kg": true, "kgs": true, "kilo": true, "kilos": true, "units": true, "unit": true, "nos": true, "x": true, "of": true}
	glueSz = regexp.MustCompile(`\d+(?:[.,]\d+)?(?:g|gm|gms|ml|l|ltr|mg|cl|oz)\b`)
)

var buyRe = regexp.MustCompile(`(?i)\b(i want|i need|i'd like|i would like|give me|i'll take|i will take|send me|can i get|can i have|please add|add|order|buy)\b`)

var qtyStop = map[string]bool{"i": true, "want": true, "need": true, "like": true, "would": true, "give": true, "me": true, "take": true,
	"will": true, "send": true, "can": true, "get": true, "have": true, "please": true, "add": true, "order": true, "buy": true,
	"some": true, "the": true, "and": true, "to": true, "my": true, "for": true, "pls": true, "d": true, "ll": true, "half": true}

// buyWords: for "I want 2 jars of coconut oil" the quantity and the words naming the product ("coconut oil").
func buyWords(text string) (int, []string, bool) {
	if !buyRe.MatchString(text) {
		return 0, nil, false
	}
	n, ok := textQty(text)
	if !ok {
		return 0, nil, false
	}
	t := glueSz.ReplaceAllString(strings.ToLower(text), " ")
	var words []string
	for _, w := range qtyTok.FindAllString(t, -1) {
		if _, err := strconv.Atoi(w); err == nil || qtyStop[w] || countU[w] || sizeU[w] || qtyWords[w] > 0 {
			continue
		}
		words = append(words, w)
	}
	return n, words, len(words) > 0
}

// textQty returns the one quantity the message names, or ok=false when it names none or several.
func textQty(text string) (int, bool) {
	t := strings.ToLower(text)
	t = glueSz.ReplaceAllString(t, " ") // "500g" is a size
	toks := qtyTok.FindAllString(t, -1)
	var found []int
	for i := 0; i < len(toks); i++ {
		w := toks[i]
		next := ""
		if i+1 < len(toks) {
			next = toks[i+1]
		}
		if n, err := strconv.Atoi(w); err == nil {
			if sizeU[next] {
				i++
				continue
			}
			if n > 0 && n <= 99 {
				found = append(found, n)
			}
			continue
		}
		switch {
		case w == "half" && next == "a" && i+2 < len(toks) && toks[i+2] == "dozen":
			found = append(found, 6)
			i += 2
		case w == "a" || w == "an":
			// "a couple", "a dozen", "a pair": the next word counts; a bare "a jar" is 1 only with a unit
			if q, ok := qtyWords[next]; ok && next != "a" && next != "an" {
				found = append(found, q)
				i++
			} else if countU[next] && next != "of" && next != "x" {
				found = append(found, 1)
				i++
			}
		default:
			if q, ok := qtyWords[w]; ok && w != "single" {
				found = append(found, q)
			}
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	return found[0], true
}
