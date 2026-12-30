package doc

import (
	"sort"
	"sync"
)

// Follow finds where line i of the old text is in the new text, counted from
// 0. If the line is gone it gives the nearest line that remains, and false.
// It only keeps the reader's place. It never decides what a diff shows.
func Follow(old, new []string, i int) (int, bool) { return Follower(old, new)(i) }

// Follower is Follow for several lines of the same texts.
func Follower(old, new []string) func(i int) (int, bool) {
	p := 0
	for p < len(old) && p < len(new) && old[p] == new[p] {
		p++
	}
	e := 0
	for e < len(old)-p && e < len(new)-p && old[len(old)-1-e] == new[len(new)-1-e] {
		e++
	}
	middle := sync.OnceValue(func() func(int) (int, bool) { return between(old, new, p, e) })
	return func(i int) (int, bool) {
		switch {
		case len(new) == 0 || i < 0:
			return 0, false
		case i >= len(old):
			return len(new) - 1, false
		case i < p:
			return i, true
		case i >= len(old)-e:
			return i + len(new) - len(old), true
		}
		return middle()(i)
	}
}

// between follows the lines after the first p and before the last e, which are
// equal in both texts.
func between(old, new []string, p, e int) func(i int) (int, bool) {
	// Between the two equal ends, lines that occur once in both texts are
	// fixed points, as long as they keep their order.
	type spot struct{ n, a, b int }
	seen := map[string]*spot{}
	for k := p; k < len(old)-e; k++ {
		s := seen[old[k]]
		if s == nil {
			s = &spot{b: -1}
			seen[old[k]] = s
		}
		s.n++
		s.a = k
	}
	for k := p; k < len(new)-e; k++ {
		if s := seen[new[k]]; s != nil {
			if s.b >= 0 {
				s.n = 2
			}
			s.b = k
		}
	}
	var all []spot
	for _, s := range seen {
		if s.n == 1 && s.b >= 0 {
			all = append(all, *s)
		}
	}
	sort.Slice(all, func(x, y int) bool { return all[x].a < all[y].a })
	fixed := rising(len(all), func(k int) int { return all[k].b })
	return func(i int) (int, bool) {
		lo, hi := [2]int{p - 1, p - 1}, [2]int{len(old) - e, len(new) - e}
		for _, k := range fixed {
			if s := all[k]; s.a <= i {
				lo = [2]int{s.a, s.b}
			} else {
				hi = [2]int{s.a, s.b}
				break
			}
		}
		if lo[0] == i {
			return lo[1], true
		}
		// Equal lines next to a fixed point belong to it.
		a, b := lo[0]+1, lo[1]+1
		for a < hi[0] && b < hi[1] && old[a] == new[b] {
			if a == i {
				return b, true
			}
			a, b = a+1, b+1
		}
		x, y := hi[0]-1, hi[1]-1
		for x >= a && y >= b && old[x] == new[y] {
			if x == i {
				return y, true
			}
			x, y = x-1, y-1
		}
		return max(0, min(b+min(i-a, max(0, y-b)), len(new)-1)), false
	}
}

// rising picks the longest run of indexes whose values go up.
func rising(n int, v func(int) int) []int {
	var tail []int
	prev := make([]int, n)
	for i := 0; i < n; i++ {
		k := sort.Search(len(tail), func(k int) bool { return v(tail[k]) >= v(i) })
		prev[i] = -1
		if k > 0 {
			prev[i] = tail[k-1]
		}
		if k == len(tail) {
			tail = append(tail, i)
		} else {
			tail[k] = i
		}
	}
	if len(tail) == 0 {
		return nil
	}
	out := make([]int, len(tail))
	for k, i := len(tail)-1, tail[len(tail)-1]; k >= 0; k-- {
		out[k] = i
		i = prev[i]
	}
	return out
}
