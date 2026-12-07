package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxRowsPerRun   = 100000 // staging cap per run
	maxRowsPerChunk = 5000
	maxChunksPerRun = 1000
	maxImportCols   = 100
	maxImportFile   = 200
	maxFirstLine    = 10_000_000
)

var runIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// chunkBody is one POST /admin/import/chunk. The page parses the file; the
// server maps and stages the rows.
type chunkBody struct {
	Run       string     `json:"run"`
	Chunk     int        `json:"chunk"`
	Chunks    int        `json:"chunks"`
	File      string     `json:"file"`
	Preset    string     `json:"preset"`
	Mapping   mapping    `json:"mapping"`
	Header    []string   `json:"header"`
	Rows      [][]string `json:"rows"`
	FirstLine int        `json:"first_line"`
}

const sqlRunUpsert = `INSERT INTO import_runs (id, file_name, preset, mapping, header_hash, chunks, created_at, updated_at) ` +
	`VALUES ($1::text, $2::text, $3::text, $4::jsonb, $5::text, $6::int, $7::timestamptz, $7::timestamptz) ON CONFLICT (id) DO NOTHING`

const sqlRunGet = `SELECT coalesce(jsonb_agg(jsonb_build_object('preset', preset, 'mapping', mapping, 'header_hash', header_hash, 'chunks', chunks, ` +
	`'state', state, 'staged', (SELECT count(*) FROM import_rows WHERE run_id = $1::text), ` +
	`'chunk_rows', (SELECT count(*) FROM import_rows WHERE run_id = $1::text AND chunk = $2::int))), '[]'::jsonb) FROM import_runs WHERE id = $1::text`

const sqlStageRows = `INSERT INTO import_rows (run_id, chunk, line, addr_hash, email, name, note, kind, suppress, tier_hint, stripe_customer, comp_until, labels, outcome, check_reason, created_at) ` +
	`SELECT $1::text, $2::int, x.line, x.addr_hash, x.email, x.name, x.note, x.kind, x.suppress, x.tier_hint, x.stripe_customer, x.comp_until::timestamptz, x.labels, ` +
	`CASE WHEN x.valid THEN '' ELSE 'invalid' END, x.reason, $4::timestamptz ` +
	`FROM jsonb_to_recordset($3::jsonb) AS x(line int, addr_hash text, email text, name text, note text, kind text, suppress text, tier_hint text, ` +
	`stripe_customer text, comp_until text, labels jsonb, valid boolean, reason text) ON CONFLICT (run_id, chunk, line) DO NOTHING`

const sqlRunStaged = `WITH u AS (UPDATE import_runs SET rows_staged = (SELECT count(*) FROM import_rows WHERE run_id = $1::text), updated_at = $2::timestamptz ` +
	`WHERE id = $1::text RETURNING rows_staged) SELECT coalesce(max(rows_staged), 0) FROM u`

// stagedRecord is a record as sqlStageRows reads it: mapped fields and the hash.
type stagedRecord struct {
	Line           int          `json:"line"`
	AddrHash       string       `json:"addr_hash"`
	Email          string       `json:"email"`
	Name           string       `json:"name"`
	Note           string       `json:"note"`
	Kind           string       `json:"kind"`
	Suppress       string       `json:"suppress"`
	TierHint       string       `json:"tier_hint"`
	StripeCustomer string       `json:"stripe_customer"`
	CompUntil      *string      `json:"comp_until"`
	Labels         []labelEntry `json:"labels"`
	Valid          bool         `json:"valid"`
	Reason         string       `json:"reason"`
}

// runInfo is what sqlRunGet answers for a run.
type runInfo struct {
	Preset     string  `json:"preset"`
	Mapping    mapping `json:"mapping"`
	HeaderHash string  `json:"header_hash"`
	Chunks     int     `json:"chunks"`
	State      string  `json:"state"`
	Staged     int     `json:"staged"`
	ChunkRows  int     `json:"chunk_rows"`
}

// serveChunk stages one chunk of a member file. It touches no member, consent
// or suppression; a repeated or out-of-order chunk leaves the same rows.
func serveChunk(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b chunkBody
	if res := decodeImport(r, &b); res != nil {
		return *res
	}
	if msg := checkChunk(b); msg != "" {
		return badRequest(msg)
	}
	recs, err := mapRows(b.Preset, b.Mapping, b.Header, b.Rows, b.FirstLine)
	if err != nil {
		return badRequest(err.Error())
	}
	key, err := nlKey()
	if err != nil {
		logWarn("import chunk key: " + hostCode(err))
		return unavailable()
	}
	staged := make([]stagedRecord, len(recs))
	for i, rec := range recs {
		staged[i] = stagedRecord{Line: rec.Line, AddrHash: suppressHash(key, rec.Email), Email: rec.Email, Name: rec.Name,
			Note: rec.Note, Kind: rec.Kind, Suppress: rec.Suppress, TierHint: rec.TierHint, StripeCustomer: rec.StripeCustomer,
			Labels: rec.Labels, Valid: rec.Valid, Reason: rec.Reason}
		if rec.CompUntil != nil {
			s := timeArg(*rec.CompUntil)
			staged[i].CompUntil = &s
		}
	}
	stamp := timeArg(now())
	mapJSON := mappingJSON(b)
	if err := dbExec(sqlRunUpsert, b.Run, b.File, b.Preset, mapJSON, headerHash(b.Header), b.Chunks, stamp); err != nil {
		logWarn("import chunk run: " + hostCode(err))
		return unavailable()
	}
	var runs []runInfo
	if err := dbJSON(sqlRunGet, &runs, b.Run, b.Chunk); err != nil || len(runs) != 1 {
		logWarn("import chunk read")
		return unavailable()
	}
	run := runs[0]
	switch {
	case run.State != "staging":
		return failReply(http.StatusConflict, "run already checked")
	case run.Preset != b.Preset || run.HeaderHash != headerHash(b.Header) || run.Chunks != b.Chunks || !sameMapping(run.Mapping, b):
		return failReply(http.StatusConflict, "file changed")
	case run.Staged-run.ChunkRows+len(staged) > maxRowsPerRun:
		return failReply(http.StatusRequestEntityTooLarge, "over 100,000 rows: split the file")
	}
	rowsJSON, _ := json.Marshal(staged)
	if err := dbExec(sqlStageRows, b.Run, b.Chunk, string(rowsJSON), stamp); err != nil {
		logWarn("import chunk stage: " + hostCode(err))
		return unavailable()
	}
	var total int
	if err := dbJSON(sqlRunStaged, &total, b.Run, stamp); err != nil {
		logWarn("import chunk count: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "run": b.Run, "chunk": b.Chunk, "staged": total})
}

// checkChunk returns what is wrong with a chunk body, or "".
func checkChunk(b chunkBody) string {
	switch {
	case !runIDRe.MatchString(b.Run):
		return "bad run"
	case b.Chunks < 1 || b.Chunks > maxChunksPerRun || b.Chunk < 0 || b.Chunk >= b.Chunks:
		return "bad chunk"
	case !fileNameOK(b.File):
		return "bad file name"
	case b.Preset != presetS && b.Preset != presetG && b.Preset != presetGeneric:
		return "unknown preset"
	case len(b.Header) == 0 || len(b.Header) > maxImportCols:
		return "bad header"
	case len(b.Rows) > maxRowsPerChunk:
		return "too many rows in a chunk"
	case b.FirstLine < 2 || b.FirstLine > maxFirstLine:
		return "bad first line"
	}
	for _, row := range b.Rows {
		if len(row) > maxImportCols {
			return "bad row"
		}
	}
	return ""
}

// fileNameOK accepts a bare file name: 1..200 characters, no path, no control character.
func fileNameOK(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > maxImportFile || strings.ContainsAny(s, `/\`) {
		return false
	}
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

// headerHash identifies a file's columns, so a chunk of another file is refused.
func headerHash(header []string) string {
	sum := sha256.Sum256([]byte(strings.Join(header, "\x00")))
	return hex.EncodeToString(sum[:])
}

// mappingJSON is what the run stores: the owner's mapping for the generic
// preset, nothing for the presets (they ignore it).
func mappingJSON(b chunkBody) string {
	m := mapping{}
	if b.Preset == presetGeneric {
		m = b.Mapping
	}
	out, _ := json.Marshal(m)
	return string(out)
}

func sameMapping(stored mapping, b chunkBody) bool {
	var want mapping
	_ = json.Unmarshal([]byte(mappingJSON(b)), &want)
	if len(stored) == 0 && len(want) == 0 {
		return true
	}
	return reflect.DeepEqual(stored, want)
}
