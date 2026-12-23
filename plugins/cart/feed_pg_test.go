package main

import (
	"testing"
	"time"
)

func TestFeedStorePG(t *testing.T) {
	e := openPG(t)
	c, err := readFeedCopy()
	if err != nil || c.Build != 0 || c.Fresh || c.Parts != 0 {
		t.Fatalf("fresh migrations: %+v %v", c, err)
	}
	if n := count(t, e, `SELECT count(*) FROM feed_state WHERE id = 1`); n != 1 {
		t.Fatalf("feed_state rows = %d", n)
	}

	claimed, build, gen, err := claimFeed()
	if err != nil || !claimed || build != 1 || gen != 0 {
		t.Fatalf("first claim: %v %d %d %v", claimed, build, gen, err)
	}
	if claimed, _, _, err = claimFeed(); err != nil || claimed {
		t.Fatalf("second claim inside the ttl: %v %v", claimed, err)
	}
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return orig().Add(feedClaimTTL + time.Second) }
	if claimed, build, _, err = claimFeed(); err != nil || !claimed || build != 1 {
		t.Fatalf("claim after the ttl: %v %d %v", claimed, build, err)
	}
	now = orig

	if err := clearFeedParts(build); err != nil {
		t.Fatal(err)
	}
	for n, body := range []string{"<item>é</item>\n", "<item>b</item>\n"} {
		if err := writeFeedPart(build, n, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := flipFeed(build, "<head>\n", 2, "k", gen); err != nil {
		t.Fatal(err)
	}
	c, err = readFeedCopy()
	if err != nil || c.Build != 1 || !c.Fresh || c.Key != "k" || c.Parts != 2 {
		t.Fatalf("after the flip: %+v %v", c, err)
	}
	body, err := readFeedBody(c)
	if want := "<head>\n<item>é</item>\n<item>b</item>\n" + feedTail; err != nil || body != want {
		t.Fatalf("body %q %v", body, err)
	}
	if n := count(t, e, `SELECT count(*) FROM feed_state WHERE claimed_at IS NOT NULL`); n != 0 {
		t.Error("the flip kept the claim")
	}

	// A stale mark makes the stored feed stale and raises the generation.
	if err := dbExec(sqlMembersStaleAll); err != nil {
		t.Fatal(err)
	}
	if c, err = readFeedCopy(); err != nil || c.Fresh || c.Gen != 1 || c.Build != 1 {
		t.Fatalf("after the stale mark: %+v %v", c, err)
	}
	// A build that began before the mark leaves the copy stale; one that began after clears it.
	claimed, build, gen, err = claimFeed()
	if err != nil || !claimed || build != 2 || gen != 1 {
		t.Fatalf("claim: %v %d %d %v", claimed, build, gen, err)
	}
	if err := writeFeedPart(build, 0, "<item>c</item>\n"); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlMembersStaleAll); err != nil {
		t.Fatal(err)
	}
	if err := flipFeed(build, "<head>\n", 1, "k", gen); err != nil {
		t.Fatal(err)
	}
	if c, _ = readFeedCopy(); c.Fresh || c.Build != 2 {
		t.Fatalf("a build that began before a stale mark cleared it: %+v", c)
	}
	claimed, build, gen, _ = claimFeed()
	if !claimed || build != 3 || gen != 2 {
		t.Fatalf("claim: %v %d %d", claimed, build, gen)
	}
	if err := writeFeedPart(build, 0, "<item>d</item>\n"); err != nil {
		t.Fatal(err)
	}
	if err := flipFeed(build, "<head>\n", 1, "k", gen); err != nil {
		t.Fatal(err)
	}
	if c, _ = readFeedCopy(); !c.Fresh || c.Build != 3 {
		t.Fatalf("a clean build is not fresh: %+v", c)
	}

	// The parts of builds below the live one go, the live one stays.
	if err := clearFeedParts(4); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM feed_parts`); n != 1 {
		t.Errorf("parts after the clear = %d, want only build 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM feed_parts WHERE build = 3`); n != 1 {
		t.Error("the live build lost its part")
	}

	// A failed build gives the claim back; an old copy is not fresh.
	if claimed, _, _, _ = claimFeed(); !claimed {
		t.Fatal("claim")
	}
	releaseFeed()
	if claimed, _, _, _ = claimFeed(); !claimed {
		t.Error("the claim was not released")
	}
	now = func() time.Time { return orig().Add(feedMaxAge + time.Minute) }
	if c, _ = readFeedCopy(); c.Fresh {
		t.Error("a copy older than feedMaxAge is fresh")
	}
}
