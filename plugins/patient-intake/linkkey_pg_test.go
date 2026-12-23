package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// storedMeta reads a pti_meta value straight from the test schema.
func storedMeta(t *testing.T, e *pgEnvT, key string) string {
	t.Helper()
	v, err := readMeta(key)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPGLinkKeyLifecycle(t *testing.T) {
	e := openPG(t)
	st, err := loadLinkKeys(now())
	if err != nil || st.State != "none" || st.Current != "" {
		t.Fatalf("empty store = %+v, %v", st, err)
	}
	first, err := rotateLinkKey(now())
	if err != nil || !strings.HasPrefix(first, linkKeyPrefix) {
		t.Fatalf("first rotate = %q, %v", first, err)
	}
	st, err = loadLinkKeys(now())
	if err != nil || st.State != "ok" || st.Current != first || st.Previous != "" {
		t.Fatalf("after first rotate = %+v, %v", st, err)
	}
	if st.Prefix != keyPrefix(first) || len(st.Prefix) != len(linkKeyPrefix)+4 {
		t.Errorf("prefix = %q", st.Prefix)
	}
	if v := storedMeta(t, e, metaLinkKey); v == first || strings.Contains(v, first) {
		t.Errorf("stored key is not sealed: %.12q", v)
	}
	second, err := rotateLinkKey(now())
	if err != nil || second == first {
		t.Fatalf("second rotate = %q, %v", second, err)
	}
	st, _ = loadLinkKeys(now())
	if st.Current != second || st.Previous != first {
		t.Fatalf("after second rotate current/previous = %q/%q", st.Current, st.Previous)
	}
	if st, _ = loadLinkKeys(now().Add(25 * time.Hour)); st.Previous != "" || st.Current != second {
		t.Errorf("25 h later = %+v", st)
	}
	if st, _ = loadLinkKeys(now().Add(23 * time.Hour)); st.Previous != first {
		t.Errorf("23 h later previous = %q", st.Previous)
	}
}

func TestPGLinkKeyUnreadable(t *testing.T) {
	e := openPG(t)
	if _, err := rotateLinkKey(now()); err != nil {
		t.Fatal(err)
	}
	e.seal.mu.Lock()
	e.seal.openErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "changed"}
	e.seal.mu.Unlock()
	st, err := loadLinkKeys(now())
	if err != nil || st.State != "unreadable" || st.Current != "" || st.Prefix != "" {
		t.Fatalf("unreadable = %+v, %v", st, err)
	}
	// A rotate still makes a new key; the unreadable one is not kept.
	if _, err := rotateLinkKey(now()); err != nil {
		t.Fatalf("rotate over an unreadable key: %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_meta WHERE key = 'link-key-prev'`); n != 0 {
		t.Errorf("previous rows = %d", n)
	}
}

func TestPGLinkKeyPairingMark(t *testing.T) {
	openPG(t)
	if slug, at, err := linkOpened(); err != nil || slug != "" || at != nil {
		t.Fatalf("no mark = %q %v %v", slug, at, err)
	}
	if _, err := rotateLinkKey(now()); err != nil {
		t.Fatal(err)
	}
	markLinkOpened("new-visit")
	slug, at, err := linkOpened()
	if err != nil || slug != "new-visit" || at == nil {
		t.Fatalf("mark = %q %v %v", slug, at, err)
	}
	markLinkOpened("other")
	if slug, _, _ = linkOpened(); slug != "other" {
		t.Errorf("mark after second open = %q", slug)
	}
	if _, err := rotateLinkKey(now()); err != nil {
		t.Fatal(err)
	}
	if slug, at, _ = linkOpened(); slug != "" || at != nil {
		t.Errorf("mark survived a rotate: %q", slug)
	}
}

// TestPGLinkKeyRotateRace: a rotate that read an older current key loses.
func TestPGLinkKeyRotateRace(t *testing.T) {
	e := openPG(t)
	if _, err := rotateLinkKey(now()); err != nil {
		t.Fatal(err)
	}
	stale := storedMeta(t, e, metaLinkKey)
	if _, err := rotateLinkKey(now()); err != nil {
		t.Fatal(err)
	}
	var res struct {
		OK bool `json:"ok"`
	}
	sealed, _ := sealValue(linkKeyContext, linkKeyPrefix+"x")
	if err := dbJSON(sqlRotateLinkKey, &res, stale, "", sealed); err != nil || res.OK {
		t.Fatalf("stale rotate ok=%v err=%v", res.OK, err)
	}
	if err := dbJSON(sqlRotateLinkKey, &res, "", "", sealed); err != nil || res.OK {
		t.Fatalf("rotate as first over an existing key ok=%v err=%v", res.OK, err)
	}
}
