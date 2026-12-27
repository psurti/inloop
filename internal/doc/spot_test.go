package doc

import (
	"math"
	"testing"
)

func TestParseSpot(t *testing.T) {
	for in, want := range map[string]Spot{
		"120": {120, 0}, "120:8": {120, 8}, "120,8": {120, 8}, "120:": {120, 0}, "120,": {120, 0}, "007:08": {7, 8},
		"99999999999999999999999": {math.MaxInt, 0}, "1:99999999999999999999999": {1, math.MaxInt},
	} {
		if got, err := ParseSpot(in); got != want || err != nil {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for in, want := range map[string]error{
		"0": ErrZero, "0:3": ErrZero, "120:0": ErrZero, "000": ErrZero,
		"": ErrNoSpot, ":": ErrNoSpot, ":8": ErrNoSpot, "1:2:3": ErrNoSpot, "1:2,": ErrNoSpot, "+4": ErrNoSpot, "-4": ErrNoSpot, "1 2": ErrNoSpot,
		" 1": ErrNoSpot, "a": ErrNoSpot, "1a": ErrNoSpot, "1:a": ErrNoSpot, "\u0661": ErrNoSpot, "1\n": ErrNoSpot,
	} {
		if got, err := ParseSpot(in); got != (Spot{}) || err != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
}

func TestSpotByte(t *testing.T) {
	for _, x := range []struct {
		line   string
		column int
		want   int
	}{
		{"abc", 0, 0}, {"abc", 1, 0}, {"abc", 3, 2}, {"abc", 4, 2}, {"abc", math.MaxInt, 2},
		{"", 0, 0}, {"", 1, 0}, {"", 9, 0},
		{"\tx", 2, 1},
		{"\u00e9t\u00e9", 2, 2}, {"\u00e9t\u00e9", 9, 3},
		{"e\u0301x", 2, 1}, {"e\u0301x", 3, 3},
		{"\ufeffab", 0, 0}, {"\ufeffab", 1, 3}, {"\ufeffab", 2, 4}, {"\ufeffab", 9, 4}, {"\ufeff", 1, 3}, {"\ufeff", 5, 3},
		{"\xff\xfeab", 3, 2},
	} {
		if got := (Spot{1, x.column}).Byte(x.line); got != x.want {
			t.Errorf("%q column %d: %d, not %d", x.line, x.column, got, x.want)
		}
	}
}
