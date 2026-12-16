package main

import "testing"

func TestHandOffQueuesToday(t *testing.T) {
	h := newFakeHost(t) // any host call fails the test
	for _, it := range []handItem{{Kind: "edit", ID: 1, EntityID: probeEntity}, {Kind: "new", ID: 2}} {
		if handOff(it) {
			t.Errorf("handOff(%+v) = true, want false until core has a public stage call", it)
		}
	}
	if len(h.calls)+len(h.kvCalls)+len(h.entityCalls) != 0 {
		t.Error("handOff made a host call")
	}
}
