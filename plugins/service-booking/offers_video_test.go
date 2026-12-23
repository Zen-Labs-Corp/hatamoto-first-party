package main

import "testing"

// TestOffersVideo: an empty team snapshot lets the link decide; a snapshot
// answers per entry id.
func TestOffersVideo(t *testing.T) {
	oldSnap, oldAt, oldOK := teamSnap, teamAt, teamOK
	defer func() { teamSnap, teamAt, teamOK = oldSnap, oldAt, oldOK }()
	teamAt, teamOK = catalogNow(), true
	teamSnap = nil
	if !offersVideo("p") {
		t.Error("an empty team snapshot must fail open")
	}
	teamSnap = []teamItem{{ID: "p", Video: true}, {ID: "m"}}
	if !offersVideo("p") || offersVideo("m") || offersVideo("other") {
		t.Error("the snapshot must decide per entry")
	}
}
