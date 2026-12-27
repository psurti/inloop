package doc

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Spot is a place that the user names, counted from 1. Column is 0 if they
// gave none.
type Spot struct{ Line, Column int }

var (
	ErrNoSpot = errors.New("this is not a line, or a line and a column")
	ErrZero   = errors.New("lines and columns are counted from 1")
)

// ParseSpot reads LINE, LINE:COLUMN or LINE,COLUMN. A number that is too large
// for the computer becomes the largest one.
func ParseSpot(s string) (p Spot, err error) {
	line, column := s, ""
	if i := strings.IndexAny(s, ":,"); i >= 0 {
		line, column = s[:i], s[i+1:]
	}
	if line == "" || strings.Trim(line+column, "0123456789") != "" {
		return p, ErrNoSpot
	}
	p.Line, _ = strconv.Atoi(line)
	p.Column, _ = strconv.Atoi(column)
	if p.Line == 0 || column != "" && p.Column == 0 {
		return Spot{}, ErrZero
	}
	return p, nil
}

// Byte finds where a column of a line begins. A column counts characters, as
// Unicode does. One beyond the end gives the last character.
func (p Spot) Byte(line string) int {
	if p.Column == 0 {
		return 0
	}
	at := len(line) - len(strings.TrimPrefix(line, "\ufeff")) // editors do not count the mark
	for n := 1; n < p.Column; n++ {
		_, w := utf8.DecodeRuneInString(line[at:])
		if at+w >= len(line) {
			break
		}
		at += w
	}
	return at
}
