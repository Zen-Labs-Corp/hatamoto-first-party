package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestPodcastImportStartsFreshWalk(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	s := syncStart.Add(-time.Minute).Format(time.RFC3339Nano)
	m.show.ReconcileStartedAt, m.show.ReconcileCursor = &s, "40"
	var cursors []any
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			cursors = append(cursors, args.(map[string]any)["cursor"])
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	if err := podcastImported(sdk.ImportEvent{Source: "feed", Created: 3}); err != nil {
		t.Fatal(err)
	}
	if len(cursors) == 0 || cursors[0] != nil {
		t.Fatalf("the walk did not restart from the first page: %v", cursors)
	}
	body := m.body()
	if !strings.Contains(body, "Plain Ep") || strings.Contains(body, "Gated") {
		t.Fatalf("feed after import:\n%s", body)
	}
	if m.items["e4"] == nil || m.show.ReconcileCursor != "" {
		t.Fatalf("items %d, cursor %q", len(m.items), m.show.ReconcileCursor)
	}
}

func TestPodcastImportNothingChangedDoesNothing(t *testing.T) {
	h := podcastFixture(t)
	fakePodcastSync(h)
	if err := podcastImported(sdk.ImportEvent{Source: "feed", Failed: 2}); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 0 {
		t.Fatalf("%d host calls", len(h.calls))
	}
}

func TestPodcastImportResetFailureIsNotAnError(t *testing.T) {
	h := podcastFixture(t)
	fakePodcastSync(h)
	h.db[sqlPodcastWalkFinished] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "down"}
	}
	if err := podcastImported(sdk.ImportEvent{Created: 1}); err != nil {
		t.Fatal(err)
	}
}
