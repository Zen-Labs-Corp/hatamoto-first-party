package main

import "errors"

// pairing is one match, as indexes into the side list.
type pairing struct{ Home, Away int }

// round is one matchday. Bye is the side index sitting out, -1 when none.
type round struct {
	Pairs []pairing
	Bye   int
}

const (
	minGenSides = 2
	maxGenSides = 40
)

var errGenSides = errors.New("A competition needs between 2 and 40 sides.")

// roundRobin schedules n sides with the circle method. An odd n gets a phantom
// side (index n); whoever meets it has the bye. A single round robin has n'-1
// rounds (n' is n rounded up to even). One place on the circle is fixed (side 0,
// or the phantom) and the others turn one place each round. Home goes to the
// side whose opponent lies 1 to (m-1)/2 places ahead, which keeps home counts
// within one; the fixed side is home against the odd places. A double round
// robin repeats the rounds with home and away swapped, so home counts are equal.
func roundRobin(n int, double bool) ([]round, error) {
	if n < minGenSides || n > maxGenSides {
		return nil, errGenSides
	}
	size := n + n%2
	m := size - 1 // places on the circle, odd
	// Even n: side 0 is fixed and side k+1 starts at place k. Odd n: the
	// phantom is fixed and side k starts at place k.
	fixed, shift := 0, 1
	if n%2 == 1 {
		fixed, shift = n, 0
	}
	rounds := make([]round, 0, 2*m)
	for r := 0; r < m; r++ {
		rd := round{Bye: -1}
		add := func(home, away int) {
			switch {
			case home >= n:
				rd.Bye = away
			case away >= n:
				rd.Bye = home
			default:
				rd.Pairs = append(rd.Pairs, pairing{home, away})
			}
		}
		for k := 0; k < m; k++ {
			l := ((r-k)%m + m) % m
			switch {
			case k == l && k%2 == 1:
				add(fixed, k+shift)
			case k == l:
				add(k+shift, fixed)
			case k < l && l-k <= (m-1)/2:
				add(k+shift, l+shift)
			case k < l:
				add(l+shift, k+shift)
			}
		}
		rounds = append(rounds, rd)
	}
	if double {
		for _, rd := range rounds[:m] {
			mirror := round{Bye: rd.Bye, Pairs: make([]pairing, len(rd.Pairs))}
			for i, p := range rd.Pairs {
				mirror.Pairs[i] = pairing{p.Away, p.Home}
			}
			rounds = append(rounds, mirror)
		}
	}
	return rounds, nil
}
