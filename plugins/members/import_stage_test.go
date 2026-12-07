package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// stageModel is the in-memory import_runs and import_rows behind the staging SQL.
type stageModel struct {
	runs map[string]*stageRun
	rows map[string]stagedRecord // "run/chunk/line"
}

type stageRun struct {
	Preset, HeaderHash, State string
	Mapping, Counts           json.RawMessage
	Chunks                    int
}

func stageKey(run string, chunk, line int) string { return fmt.Sprintf("%s/%d/%d", run, chunk, line) }

func (m *stageModel) count(run string, chunk int) (all, inChunk int) {
	for k := range m.rows {
		if strings.HasPrefix(k, run+"/") {
			all++
			if strings.HasPrefix(k, fmt.Sprintf("%s/%d/", run, chunk)) {
				inChunk++
			}
		}
	}
	return
}

// useStage registers the staging statements and the install key.
func (h *fakeHost) useStage() *stageModel {
	m := &stageModel{runs: map[string]*stageRun{}, rows: map[string]stagedRecord{}}
	h.db[sqlKeyInsert] = func([]any) (string, int64, error) { return "", 1, nil }
	h.db[sqlKeySelect] = func([]any) (string, int64, error) { return `"` + hex.EncodeToString(testKey) + `"`, 0, nil }
	h.db[sqlRunUpsert] = func(a []any) (string, int64, error) {
		id := a[0].(string)
		if m.runs[id] != nil {
			return "", 0, nil
		}
		m.runs[id] = &stageRun{Preset: a[2].(string), Mapping: json.RawMessage(a[3].(string)), HeaderHash: a[4].(string),
			Chunks: int(a[5].(float64)), State: "staging"}
		return "", 1, nil
	}
	h.db[sqlRunGet] = func(a []any) (string, int64, error) {
		run := m.runs[a[0].(string)]
		if run == nil {
			return `[]`, 0, nil
		}
		all, in := m.count(a[0].(string), int(a[1].(float64)))
		return mustJSON([]any{map[string]any{"preset": run.Preset, "mapping": run.Mapping, "header_hash": run.HeaderHash,
			"chunks": run.Chunks, "state": run.State, "staged": all, "chunk_rows": in}}), 0, nil
	}
	h.db[sqlStageRows] = func(a []any) (string, int64, error) {
		var recs []stagedRecord
		if err := json.Unmarshal([]byte(a[2].(string)), &recs); err != nil {
			h.t.Fatal(err)
		}
		var added int64
		for _, r := range recs {
			k := stageKey(a[0].(string), int(a[1].(float64)), r.Line)
			if _, dup := m.rows[k]; !dup {
				m.rows[k] = r
				added++
			}
		}
		return "", added, nil
	}
	h.db[sqlRunStaged] = func(a []any) (string, int64, error) {
		all, _ := m.count(a[0].(string), -1)
		return fmt.Sprint(all), 0, nil
	}
	return m
}

const testRun = "0123456789abcdef0123456789abcdef"

func chunkJSON(t *testing.T, b chunkBody) string {
	t.Helper()
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// fixtureChunks splits a fixture into n chunks of equal size (the last takes the rest).
func fixtureChunks(t *testing.T, file, preset string, m mapping, n int) []chunkBody {
	t.Helper()
	header, rows := readImportFixture(t, file)
	per := len(rows) / n
	var out []chunkBody
	for i := 0; i < n; i++ {
		end := (i + 1) * per
		if i == n-1 {
			end = len(rows)
		}
		out = append(out, chunkBody{Run: testRun, Chunk: i, Chunks: n, File: file, Preset: preset, Mapping: m,
			Header: header, Rows: rows[i*per : end], FirstLine: 2 + i*per})
	}
	return out
}

func send(t *testing.T, b chunkBody) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/import/chunk", nil, asOwner, chunkJSON(t, b))
}

func stagedSorted(m *stageModel) []stagedRecord {
	var keys []string
	for k := range m.rows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m.rows[keys[i]].Line < m.rows[keys[j]].Line })
	var out []stagedRecord
	for _, k := range keys {
		out = append(out, m.rows[k])
	}
	return out
}

func TestImportChunks(t *testing.T) {
	genericMap := mapping{"email": "Mail", "name": "Full name", "status": "State", "stripe_customer_id": "Customer"}

	t.Run("stages what mapRows maps", func(t *testing.T) {
		h := newFakeHost(t)
		model := h.useStage()
		useClock(t, t0)
		chunks := fixtureChunks(t, "platform_g.csv", presetG, nil, 3)
		for _, c := range chunks {
			if code, out := send(t, c); code != 200 || out["ok"] != true {
				t.Fatalf("chunk %d: %d %v", c.Chunk, code, out)
			}
		}
		header, rows := readImportFixture(t, "platform_g.csv")
		recs, err := mapRows(presetG, nil, header, rows, 2)
		if err != nil {
			t.Fatal(err)
		}
		got := stagedSorted(model)
		if len(got) != len(recs) {
			t.Fatalf("%d staged, want %d", len(got), len(recs))
		}
		for i, rec := range recs {
			g := got[i]
			if g.Line != rec.Line || g.Email != rec.Email || g.Valid != rec.Valid || g.Kind != rec.Kind || g.Suppress != rec.Suppress ||
				g.StripeCustomer != rec.StripeCustomer || g.TierHint != rec.TierHint || g.Name != rec.Name || g.Reason != rec.Reason ||
				!reflect.DeepEqual(g.Labels, rec.Labels) {
				t.Errorf("row %d: staged %+v, mapped %+v", rec.Line, g, rec)
			}
			if want := suppressHash(testKey, rec.Email); g.AddrHash != want {
				t.Errorf("row %d hash %s, want %s", rec.Line, g.AddrHash, want)
			}
		}
		// the same address in another case hashes alike: the later row is a duplicate for the dry run
		if got[0].AddrHash != got[8].AddrHash {
			t.Error("case-folded addresses hash differently")
		}
	})

	t.Run("order and repeats change nothing", func(t *testing.T) {
		h := newFakeHost(t)
		model := h.useStage()
		useClock(t, t0)
		chunks := fixtureChunks(t, "platform_g.csv", presetG, nil, 3)
		for _, i := range []int{2, 0, 1, 1, 2} {
			if code, out := send(t, chunks[i]); code != 200 {
				t.Fatalf("chunk %d: %d %v", i, code, out)
			}
		}
		inOrder := newFakeHost(t)
		want := inOrder.useStage()
		for _, c := range chunks {
			send(t, c)
		}
		if !reflect.DeepEqual(model.rows, want.rows) || len(model.rows) != 12 {
			t.Fatalf("%d rows after reordering and repeats, want the same 12 as in order", len(model.rows))
		}
		code, out := send(t, chunks[1])
		if code != 200 || out["staged"] != float64(12) {
			t.Fatalf("repeat: %d %v", code, out)
		}
	})

	t.Run("a changed file is refused", func(t *testing.T) {
		h := newFakeHost(t)
		model := h.useStage()
		useClock(t, t0)
		chunks := fixtureChunks(t, "generic.csv", presetGeneric, genericMap, 2)
		if code, out := send(t, chunks[0]); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		other := chunks[1]
		other.Mapping = mapping{"email": "Mail", "name": "Remark", "status": "State", "stripe_customer_id": "Customer"}
		if code, out := send(t, other); code != 409 || out["error"] != "file changed" {
			t.Errorf("mapping: %d %v", code, out)
		}
		other = chunks[1]
		other.Header = append([]string{}, other.Header...)
		other.Header[1] = "Name"
		other.Mapping = mapping{"email": "Mail"}
		if code, _ := send(t, other); code != 409 {
			t.Errorf("header: %d", code)
		}
		other = chunks[1]
		other.Chunks = 3
		if code, _ := send(t, other); code != 409 {
			t.Errorf("chunk count: %d", code)
		}
		model.runs[testRun].State = "checked"
		if code, out := send(t, chunks[1]); code != 409 || out["error"] != "run already checked" {
			t.Errorf("checked run: %d %v", code, out)
		}
	})

	t.Run("run size cap", func(t *testing.T) {
		h := newFakeHost(t)
		model := h.useStage()
		useClock(t, t0)
		const full = maxRowsPerRun / maxRowsPerChunk
		mk := func(chunk, n int) chunkBody {
			rows := make([][]string, n)
			for i := range rows {
				rows[i] = []string{fmt.Sprintf("m%d-%d@example.com", chunk, i)}
			}
			return chunkBody{Run: testRun, Chunk: chunk, Chunks: full + 1, File: "big.csv", Preset: presetGeneric,
				Mapping: mapping{"email": "e"}, Header: []string{"e"}, Rows: rows, FirstLine: 2 + chunk*maxRowsPerChunk}
		}
		for c := 0; c < full; c++ {
			if code, out := send(t, mk(c, maxRowsPerChunk)); code != 200 {
				t.Fatalf("chunk %d: %d %v", c, code, out)
			}
		}
		if len(model.rows) != maxRowsPerRun {
			t.Fatalf("%d staged", len(model.rows))
		}
		if code, out := send(t, mk(full, 1)); code != 413 {
			t.Fatalf("100,001st row: %d %v", code, out)
		}
		if len(model.rows) != maxRowsPerRun {
			t.Error("the refused chunk was staged")
		}
		if code, _ := send(t, mk(3, maxRowsPerChunk)); code != 200 {
			t.Errorf("repeat of a staged chunk at the cap: %d", code)
		}
		tooMany := mk(0, maxRowsPerChunk+1)
		if code, _ := send(t, tooMany); code != 400 {
			t.Errorf("chunk over %d rows: %d", maxRowsPerChunk, code)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		h := newFakeHost(t)
		model := h.useStage()
		useClock(t, t0)
		good := fixtureChunks(t, "platform_g.csv", presetG, nil, 1)[0]
		over := good
		over.Rows = [][]string{{"1", strings.Repeat("x", maxImportBody), "a", "b", "true", "false", "", "", "", "", ""}}
		if code, _ := send(t, over); code != 413 {
			t.Errorf("body over 900 KiB: %d", code)
		}
		cases := map[string]func(*chunkBody){
			"bad run id":     func(b *chunkBody) { b.Run = "XYZ" },
			"chunk range":    func(b *chunkBody) { b.Chunk = b.Chunks },
			"file path":      func(b *chunkBody) { b.File = "../members.csv" },
			"empty file":     func(b *chunkBody) { b.File = "" },
			"unknown preset": func(b *chunkBody) { b.Preset = "other" },
			"no email col":   func(b *chunkBody) { b.Preset = presetGeneric; b.Mapping = mapping{"name": "name"} },
			"first line":     func(b *chunkBody) { b.FirstLine = 0 },
		}
		for name, mod := range cases {
			b := good
			mod(&b)
			if code, _ := send(t, b); code != 400 {
				t.Errorf("%s: %d", name, code)
			}
		}
		if len(model.rows) != 0 || len(model.runs) != 0 {
			t.Error("a refused chunk reached the database")
		}
		n := len(h.calls)
		if code, _ := adminPost(t, "/admin/import/chunk", nil, asEditor, chunkJSON(t, good)); code != 403 {
			t.Errorf("editor: %d", code)
		}
		if len(h.calls) != n {
			t.Error("an editor request reached the host")
		}
	})

	t.Run("no member data is written", func(t *testing.T) {
		h := newFakeHost(t)
		h.useStage()
		useClock(t, t0)
		for _, c := range fixtureChunks(t, "platform_s.csv", presetS, nil, 2) {
			send(t, c)
		}
		for _, c := range h.dbCalls() {
			for _, table := range []string{"members", "consents", "suppressions", "segments", "member_segments", "welcomes"} {
				if strings.Contains(c.sql, " "+table+" ") || strings.HasSuffix(c.sql, " "+table) {
					t.Errorf("staging touches %s: %.100q", table, c.sql)
				}
			}
		}
		assertNoSecrets(t, h.logs)
	})
}
