package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// vocab mixes ASCII with words whose lower case changes the byte length
// (U+0130, the Kelvin sign U+212A and the Ohm sign U+2126 shrink it; U+023A
// grows it from 2 to 3 bytes) or that carry non-ASCII letters.
var vocab = []string{
	"Backup", "restore", "Server", "settings", "Network", "deploy", "Cache", "queue", "Install", "upgrade",
	"Monitor", "alerts", "Storage", "volume", "Access", "tokens", "Search", "index", "Export", "import",
	"\u0130zmir", "\u2126mega", "\u023Aaa", "\u212Aelvin", "\u00dcber", "caf\u00e9", "na\u00efve", "Stra\u00dfe", "\u03a9mega", "ZONE",
}

func sentence(r *rand.Rand, words int) string {
	parts := make([]string, words)
	for i := range parts {
		parts[i] = vocab[r.IntN(len(vocab))]
	}
	return strings.Join(parts, " ")
}

// realDocs makes n deterministic docs shaped like a real docs site: a cased
// title, a ~25 word description and ~300 words of body; every 7th doc has no
// description.
func realDocs(n int) []entity {
	r := rand.New(rand.NewPCG(1, 2))
	docs := make([]entity, 0, n)
	for i := range n {
		parent := ""
		if i%10 != 0 {
			parent = fmt.Sprint("id", i-i%10)
		}
		desc := sentence(r, 25)
		if i%7 == 0 {
			desc = ""
		}
		title := vocab[r.IntN(len(vocab))] + " " + vocab[r.IntN(4)]
		docs = append(docs, page(fmt.Sprint("id", i), fmt.Sprint("s", i), parent, title, desc, "<p>"+sentence(r, 300)+"</p>"))
	}
	return docs
}

// rankOld is the ranking as it was before the index was kept lower-cased in
// memory; it is the reference for rank.
func rankOld(entries []indexEntry, terms []string, limit int) []indexEntry {
	type hit struct {
		e     indexEntry
		score int
	}
	var hits []hit
	for _, e := range entries {
		text := lower(e.Text)
		title, desc := lower(e.Title), string([]rune(text)[:min(e.DescLen, utf8.RuneCountInString(text))])
		total := 0
		for _, t := range terms {
			s := 0
			switch {
			case strings.Contains(title, t):
				s = scoreTitle
			case strings.Contains(desc, t):
				s = scoreDesc
			case strings.Contains(text, t):
				s = scoreText
			}
			if s == 0 {
				total = 0
				break
			}
			total += s
		}
		if total > 0 {
			hits = append(hits, hit{e, total})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return lower(hits[i].e.Title) < lower(hits[j].e.Title)
	})
	out := make([]indexEntry, 0, min(limit, len(hits)))
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.e)
	}
	return out
}

func TestRankMatchesOldAlgorithm(t *testing.T) {
	listHost(t, realDocs(500), newKV())
	entries, err := buildIndex("doc")
	if err != nil || len(entries) != 500 {
		t.Fatalf("got %d entries: %v", len(entries), err)
	}
	prepared := prepare(entries)
	var queries [][]string
	for _, w := range vocab {
		queries = append(queries, []string{lower(w)})
	}
	for _, q := range []string{
		"back", "ser", "e", "BACKUP", "Server Settings", "backup restore", "cache queue deploy",
		"\u00fcber", "i\u0307zmir", "izmir", "\u03c9", "\u03c9mega", "caf\u00e9", "stra", "zone", "zzzqqq", "backup zzzqqq",
	} {
		queries = append(queries, strings.Fields(lower(q)))
	}
	tied := false
	for _, q := range queries {
		for _, limit := range []int{10, len(entries)} {
			got, want := rank(prepared, q, limit), rankOld(entries, q, limit)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("query %q limit %d: rank differs from the old algorithm", q, limit)
			}
			if limit == len(entries) && len(got) > maxResults {
				for i := 1; i < len(got); i++ {
					if lower(got[i].Title) == lower(got[i-1].Title) {
						tied = true
					}
				}
			}
		}
	}
	if !tied {
		t.Fatal("no query ranked equal titles, so the stable tie-break is not exercised")
	}
}

// benchHost serves settings, one page of docs and kv, like searchHost.
func benchHost(tb testing.TB, docs []entity) {
	tb.Helper()
	kv := newKV()
	oldHost := callHost
	resetIndexCache()
	tb.Cleanup(func() { callHost = oldHost; resetIndexCache() })
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "log":
			return nil
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		case sdk.FnEntitiesList:
			b, _ := json.Marshal(map[string]any{"items": docs})
			return json.Unmarshal(b, out)
		}
		raw, _ := json.Marshal(args)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		return kv.reply(call{Fn: fn, Args: m}, out)
	}
}

// warmP50 is the median time of runs warm searches for q.
func warmP50(q string, runs int) time.Duration {
	search(q) // cold: builds the index
	times := make([]time.Duration, runs)
	for i := range times {
		start := time.Now()
		search(q)
		times[i] = time.Since(start)
	}
	slices.Sort(times)
	return times[runs/2]
}

// TestSearchWarmScales checks that a warm search over 500 docs costs about
// what it does over 30: the index is not parsed or lower-cased per request.
// The bound is generous (the old code measured 11-24x) and the timing is
// retried; TestSearchWarmUsesMemory is the exact guard.
func TestSearchWarmScales(t *testing.T) {
	if testing.Short() || os.Getenv("CI_SLOW") != "" {
		t.Skip("timing test skipped under -short or CI_SLOW")
	}
	mix := []string{"zzzqqq", "backup restore", "e"}
	total := func(docs []entity) time.Duration {
		benchHost(t, docs)
		var sum time.Duration
		for _, q := range mix {
			sum += warmP50(q, 101)
		}
		return sum
	}
	for attempt := range 3 {
		small, large := total(realDocs(30)), total(realDocs(500))
		ratio := float64(large) / float64(small)
		t.Logf("attempt %d: 30 docs %v, 500 docs %v, ratio %.1f", attempt+1, small, large, ratio)
		if ratio <= 6 {
			return
		}
	}
	t.Fatal("warm search at 500 docs is more than 6x the 30-doc time")
}

func BenchmarkSearchWarm(b *testing.B) {
	for _, n := range []int{30, 500} {
		for _, q := range []string{"zzzqqq", "backup restore"} {
			b.Run(fmt.Sprintf("docs=%d/q=%s", n, q), func(b *testing.B) {
				benchHost(b, realDocs(n))
				search(q)
				for b.Loop() {
					search(q)
				}
			})
		}
	}
}

// TestOverBudgetIndexIsNotKept forces a tiny budget: the index must not be
// retained or bulk-lowered, the results must equal the kept path's, and the
// warning is logged once per index version.
func TestOverBudgetIndexIsNotKept(t *testing.T) {
	docs := realDocs(60)
	benchHost(t, docs)
	warns := 0
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]string); fn == "log" && ok && m["level"] == "warn" {
			warns++
		}
		return inner(fn, args, out)
	}
	queries := []string{"backup", "backup restore", "e", "zzzqqq", "izmir", "\u023aaa", "kelvin", "\u00fcber"}
	run := func(q string) string { return search(q).Body }

	want := map[string]string{}
	for _, q := range queries { // kept path
		want[q] = run(q)
	}
	if cachedIndex == nil {
		t.Fatal("the default budget keeps 60 docs")
	}

	resetIndexCache()
	old := cacheMaxBytes
	cacheMaxBytes = 1 << 10
	t.Cleanup(func() { cacheMaxBytes = old })
	warns, estimateRuns = 0, 0
	for range 3 {
		for _, q := range queries {
			if got := run(q); got != want[q] {
				t.Fatalf("query %q: over-budget result differs from the kept path", q)
			}
			if cachedIndex != nil {
				t.Fatal("an over-budget index was retained")
			}
		}
	}
	if warns != 1 {
		t.Fatalf("%d over-budget warnings for one index version, want 1", warns)
	}
	if estimateRuns != 1 {
		t.Fatalf("size estimated %d times for one refused index version, want 1", estimateRuns)
	}
	entries, err := loadIndex("doc")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.prepared || e.title != "" || e.text != "" {
			t.Fatal("over-budget entries were lower-cased in bulk")
		}
	}
}

// cyrillicDocs makes n docs of cased Cyrillic text of the size the plugin keeps.
func cyrillicDocs(n int) []entity {
	words := []string{"Резервное", "копирование", "Сервер", "настройки", "Сеть", "Хранилище", "Доступ", "Поиск"}
	r := rand.New(rand.NewPCG(3, 4))
	docs := make([]entity, 0, n)
	for i := range n {
		var b strings.Builder
		for b.Len() < 3900 { // ~2000 runes of 2 bytes
			b.WriteString(words[r.IntN(len(words))] + " ")
		}
		docs = append(docs, page(fmt.Sprint("id", i), fmt.Sprint("s", i), "", words[i%len(words)]+" "+fmt.Sprint(i), "", "<p>"+b.String()+"</p>"))
	}
	return docs
}

// TestIndexEstimateBoundsRetainedSize checks that the estimate made before
// lowering is never below what the prepared index holds and within 1% of it,
// and logs the numbers.
func TestIndexEstimateBoundsRetainedSize(t *testing.T) {
	for _, tc := range []struct {
		name string
		gen  func(int) []entity
	}{{"ascii", realDocs}, {"cyrillic", cyrillicDocs}} {
		for _, n := range []int{518, 1000} {
			listHost(t, tc.gen(n), newKV())
			entries, err := buildIndex("doc")
			if err != nil {
				t.Fatal(err)
			}
			held := 0
			for _, e := range prepare(entries) {
				held += 160 + len(e.ID) + len(e.Title) + len(e.Section) + len(e.Group) + len(e.Path) + len(e.Text)
				if e.title != e.Title {
					held += len(e.title)
				}
				if e.text != e.Text {
					held += len(e.text)
				}
			}
			est := estimateBytes(entries, math.MaxInt)
			t.Logf("%s %d docs: estimate %d, held %d, budget %d, kept %v", tc.name, n, est, held, cacheMaxBytes, est <= cacheMaxBytes)
			if est < held || est > held+held/100 {
				t.Fatalf("%s %d: estimate %d is not within [%d, +1%%] of the retained size", tc.name, n, est, held)
			}
		}
	}
}
