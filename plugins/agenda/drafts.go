package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxBatches       = 15
	maxBatchBytes    = 4096
	maxDraftRows     = 1000
	maxDraftLinks    = 6
	draftsLinkBudget = 4 * time.Second
)

// draftSpeaker and draftSession are the compact objects the run reads. They have
// no email field on purpose: nothing a visitor sent privately reaches an entry.
type draftSpeaker struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Role    string   `json:"role,omitempty"`
	Company string   `json:"company,omitempty"`
	Bio     string   `json:"bio,omitempty"`
	Links   []string `json:"links,omitempty"`
}

type draftSession struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Abstract string   `json:"abstract,omitempty"`
	Format   string   `json:"format,omitempty"`
	Level    string   `json:"level,omitempty"`
	Track    string   `json:"track,omitempty"`
	Speakers []string `json:"speakers"`
	held     bool     // the speaker has no page yet
}

// stepPack is one run step: its inputs, how many items they hold and how many
// are still to do (left counts the packed ones too).
type stepPack struct {
	Left      int               `json:"left"`
	Packed    int               `json:"packed"`
	Held      int               `json:"held,omitempty"`
	Shortened int               `json:"shortened,omitempty"`
	Inputs    map[string]string `json:"inputs"`
}

const draftsCountsSQL = `SELECT jsonb_build_object(
  'accepted', count(*) FILTER (WHERE p.status IN ('accepted', 'confirmed')),
  'confirmed', count(*) FILTER (WHERE p.status = 'confirmed'),
  'waiting', count(*) FILTER (WHERE p.status = 'accepted' AND d.answer IS NULL))
FROM proposals p LEFT JOIN decisions d ON d.proposal_id = p.id`

const draftsUnlinkedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM proposals p JOIN speakers_map s ON s.id = p.speaker_id
  WHERE p.status = 'confirmed' AND (p.session_entry_id IS NULL OR s.entry_id IS NULL)))`

const draftSpeakersSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.id), '[]'::jsonb) FROM (
  SELECT DISTINCT s.id, COALESCE(s.name, '') AS name, COALESCE(s.role, '') AS role, COALESCE(s.company, '') AS company,
    COALESCE(s.bio, '') AS bio, COALESCE(s.links, '[]'::jsonb) AS links
  FROM proposals p JOIN speakers_map s ON s.id = p.speaker_id
  WHERE p.status = 'confirmed' AND s.entry_id IS NULL
  ORDER BY s.id LIMIT 1000) r`

const draftSessionsSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.id), '[]'::jsonb) FROM (
  SELECT p.id, p.title, p.abstract, p.format, p.level, p.track, COALESCE(s.entry_id, '') AS speaker_entry
  FROM proposals p JOIN speakers_map s ON s.id = p.speaker_id
  WHERE p.status = 'confirmed' AND p.session_entry_id IS NULL
  ORDER BY p.id LIMIT 1000) r`

// serveDrafts lets the owner see how far the agenda pages are and packs what
// the two run steps stage. It records the pages the owner published since the
// last call first, so what was published is not packed again.
func serveDrafts(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil || r.User.ID == "" || r.User.Role != "owner" {
		return failJSON(http.StatusForbidden, "Only the owner can prepare the pages.")
	}
	s := loadSettings()
	if s.unread {
		return failJSON(http.StatusServiceUnavailable, "The drafts cannot be read yet.")
	}
	var unlinked bool
	if dbJSON(draftsUnlinkedSQL, &unlinked) == nil && unlinked {
		linkStaged(s, clock().Add(draftsLinkBudget))
	}
	var counts map[string]int
	var speakers []draftSpeaker
	var rows []struct {
		draftSession
		Entry string `json:"speaker_entry"`
	}
	if dbJSON(draftsCountsSQL, &counts) != nil || dbJSON(draftSpeakersSQL, &speakers) != nil ||
		dbJSON(draftSessionsSQL, &rows) != nil {
		return failJSON(http.StatusServiceUnavailable, "The drafts cannot be read yet.")
	}
	for i := range speakers {
		cleanSpeaker(&speakers[i])
	}
	var sessions []draftSession
	held := 0
	for _, row := range rows {
		if row.Entry == "" {
			held++
			continue
		}
		it := row.draftSession
		it.Title, it.Format, it.Level, it.Track = singleLine(it.Title), singleLine(it.Format), singleLine(it.Level), singleLine(it.Track)
		it.Speakers = []string{row.Entry}
		sessions = append(sessions, it)
	}
	sp := stepPack{Left: len(speakers)}
	sp.Inputs, sp.Packed, sp.Shortened = pack("speakers", speakers, func(it *draftSpeaker) bool { return cutText(&it.Bio) })
	se := stepPack{Left: len(sessions), Held: held}
	se.Inputs, se.Packed, se.Shortened = pack("sessions", sessions, func(it *draftSession) bool { return cutText(&it.Abstract) })
	return writeOK(map[string]any{
		"counts": counts, "speakers": sp, "sessions": se,
		"no_origin": siteOrigin(s) == "",
	})
}

// cleanSpeaker flattens the one-line fields and keeps only http(s) links.
func cleanSpeaker(it *draftSpeaker) {
	it.Name, it.Role, it.Company = singleLine(it.Name), singleLine(it.Role), singleLine(it.Company)
	var links []string
	for _, l := range it.Links {
		l = strings.TrimSpace(l)
		if (strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")) && len(l) <= maxLinkLen && len(links) < maxDraftLinks {
			links = append(links, l)
		}
	}
	it.Links = links
}

// cutText drops a tenth of the runes of *s (at least one), on a rune boundary.
// It reports false when there is nothing left to cut.
func cutText(s *string) bool {
	r := []rune(*s)
	if len(r) == 0 {
		return false
	}
	n := len(r) - max(1, len(r)/10)
	*s = string(r[:n])
	return true
}

// pack fills batch_1..batch_15 greedily with JSON arrays of at most 4096 bytes
// and names the step. An item that is too big alone is shortened with shrink;
// shortened counts those. Items that do not fit in 15 batches stay for the next call.
func pack[T any](step string, items []T, shrink func(*T) bool) (inputs map[string]string, packed, shortened int) {
	inputs = map[string]string{"step": step}
	var batch []json.RawMessage
	size, batches := 2, 0
	flush := func() {
		if len(batch) == 0 {
			return
		}
		b, _ := json.Marshal(batch)
		batches++
		inputs["batch_"+strconv.Itoa(batches)] = string(b)
		batch, size = nil, 2
	}
	for _, it := range items {
		b, err := json.Marshal(it)
		cut := false
		for err == nil && len(b)+2 > maxBatchBytes && shrink(&it) {
			cut = true
			b, err = json.Marshal(it)
		}
		if err != nil || len(b)+2 > maxBatchBytes {
			continue
		}
		add := len(b)
		if len(batch) > 0 {
			add++
		}
		if size+add > maxBatchBytes {
			flush()
			add = len(b)
		}
		if batches == maxBatches {
			break
		}
		batch = append(batch, b)
		size += add
		packed++
		if cut {
			shortened++
		}
	}
	flush()
	return inputs, packed, shortened
}
