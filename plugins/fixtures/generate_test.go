package main

import (
	"fmt"
	"testing"
)

func TestRoundRobin(t *testing.T) {
	sizes := []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 40}
	for _, n := range sizes {
		for _, double := range []bool{false, true} {
			t.Run(fmt.Sprintf("n=%d double=%v", n, double), func(t *testing.T) { checkRoundRobin(t, n, double) })
		}
	}
	for _, n := range []int{-1, 0, 1, 41} {
		if _, err := roundRobin(n, true); err == nil {
			t.Errorf("n=%d accepted", n)
		}
	}
}

func checkRoundRobin(t *testing.T, n int, double bool) {
	rounds, err := roundRobin(n, double)
	if err != nil {
		t.Fatal(err)
	}
	half := n - 1 + n%2
	want := half
	if double {
		want = 2 * half
	}
	if len(rounds) != want {
		t.Fatalf("%d rounds, want %d", len(rounds), want)
	}
	ordered := map[pairing]int{}
	home := make([]int, n)
	byes := make([][2]int, n)
	total := 0
	for k, rd := range rounds {
		seen := map[int]bool{}
		for _, p := range rd.Pairs {
			if p.Home == p.Away || p.Home < 0 || p.Away < 0 || p.Home >= n || p.Away >= n {
				t.Fatalf("round %d: bad pair %+v", k, p)
			}
			for _, s := range []int{p.Home, p.Away} {
				if seen[s] {
					t.Fatalf("round %d: side %d plays twice", k, s)
				}
				seen[s] = true
			}
			ordered[p]++
			home[p.Home]++
			total++
		}
		if n%2 == 0 {
			if rd.Bye != -1 || len(seen) != n {
				t.Fatalf("round %d: bye %d, %d sides playing", k, rd.Bye, len(seen))
			}
			continue
		}
		if rd.Bye < 0 || rd.Bye >= n || seen[rd.Bye] || len(seen) != n-1 {
			t.Fatalf("round %d: bad bye %d", k, rd.Bye)
		}
		byes[rd.Bye][k/half]++
	}
	if double && total != n*(n-1) || !double && total != n*(n-1)/2 {
		t.Fatalf("%d matches", total)
	}
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if i == j {
				continue
			}
			got := ordered[pairing{i, j}]
			if !double {
				got += ordered[pairing{j, i}]
			}
			if got != 1 {
				t.Fatalf("pair %d-%d met %d times", i, j, got)
			}
		}
	}
	if n%2 == 1 {
		for s, b := range byes {
			if b[0] != 1 || double && b[1] != 1 {
				t.Fatalf("side %d byes %v", s, b)
			}
		}
	}
	lo, hi := home[0], home[0]
	for _, h := range home {
		lo, hi = min(lo, h), max(hi, h)
	}
	if double && lo != hi || !double && hi-lo > 1 {
		t.Fatalf("home counts %v", home)
	}
}
