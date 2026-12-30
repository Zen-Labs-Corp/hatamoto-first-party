package main

import (
	"encoding/json"
	"errors"
	"time"
)

// cfpMailsPerHour caps the mails (receipts and edit notices) one speaker
// email may cost per hour.
const cfpMailsPerHour = 5

var (
	errLimit = errors.New("limit") // the email already has the most proposals allowed
	errBusy  = errors.New("busy")  // parallel posts for one email kept taking the free slot
	errFull  = errors.New("full")  // the site already took its most new proposals this hour
)

// editView is a proposal as the edit form shows it.
type editView struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Abstract string   `json:"abstract"`
	Format   string   `json:"format"`
	Level    string   `json:"level"`
	Track    string   `json:"track"`
	Notes    string   `json:"notes"`
	Email    string   `json:"email"`
	Name     string   `json:"name"`
	Bio      string   `json:"bio"`
	Links    []string `json:"links"`
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func linksJSON(links []string) string {
	if links == nil {
		links = []string{}
	}
	b, _ := json.Marshal(links)
	return string(b)
}

// insertProposalSQL stores a proposal in one statement. The speaker row is
// upserted without touching an existing speaker's details (an unauthenticated
// post must not rewrite a bio); the lowest free slot of 1..$5 is picked among
// the speaker's live proposals, and the partial unique index on
// (speaker_id, slot) makes the limit hold when two posts pick the same slot:
// the loser inserts nothing. The site-wide hourly cap ($13) is counted in the
// same statement as the insert, not in a read before it, so the gap between
// reading and writing is gone (posts that start at the very same moment still
// share one snapshot). A refused post writes nothing, not even the speaker.
const insertProposalSQL = `WITH cap AS (
  SELECT (SELECT count(*) FROM proposals WHERE created_at > $12::timestamptz - interval '1 hour') >= $13::int AS site_full),
sp AS (
  INSERT INTO speakers_map (email, name, bio, links)
  SELECT $1::text, $2::text, $3::text, $4::jsonb WHERE NOT (SELECT site_full FROM cap)
  ON CONFLICT (email) DO UPDATE SET email = EXCLUDED.email
  RETURNING id),
free AS (
  SELECT sp.id AS speaker_id,
    (SELECT min(g) FROM generate_series(1, $5::int) AS g
      WHERE g NOT IN (SELECT p.slot FROM proposals p
        WHERE p.speaker_id = sp.id AND p.status <> 'withdrawn' AND p.slot IS NOT NULL)) AS slot
  FROM sp),
ins AS (
  INSERT INTO proposals (speaker_id, slot, title, abstract, format, level, track, notes, consent_at, created_at, updated_at)
  SELECT speaker_id, slot, $6::text, $7::text, $8::text, $9::text, $10::text, $11::text, $12::timestamptz, $12::timestamptz, $12::timestamptz
  FROM free WHERE slot IS NOT NULL
  ON CONFLICT DO NOTHING
  RETURNING id),
m AS (INSERT INTO outbox (mail, proposal_id, created_at) SELECT 'proposal-received', id, $12::timestamptz FROM ins RETURNING 1)
SELECT jsonb_build_object('id', COALESCE((SELECT id FROM ins), 0), 'slot', (SELECT slot FROM free), 'full', (SELECT site_full FROM cap))`

// insertProposal stores a new proposal and queues its receipt mail. It
// returns errLimit when the speaker has perEmail live proposals, errFull when
// the site took cfpNewPerHour proposals in the last hour, errBusy when a
// parallel post won the slot twice in a row.
func insertProposal(in proposalInput, perEmail int, now time.Time) (int64, error) {
	for try := 0; try < 2; try++ {
		var res struct {
			ID   int64 `json:"id"`
			Slot *int  `json:"slot"`
			Full bool  `json:"full"`
		}
		err := dbJSON(insertProposalSQL, &res, in.Email, in.Name, in.Bio, linksJSON(in.Links), perEmail,
			in.Title, in.Abstract, in.Format, in.Level, in.Track, in.Notes, stamp(now), cfpNewPerHour)
		if err != nil {
			return 0, err
		}
		if res.Full {
			return 0, errFull
		}
		if res.Slot == nil {
			return 0, errLimit
		}
		if res.ID != 0 {
			return res.ID, nil
		}
	}
	return 0, errBusy
}

// cfpNewPerHour caps the new proposals the whole site takes per hour. It bounds
// a flood of made-up speakers and receipts; a cap per visitor would need the
// client key permission.
const cfpNewPerHour = 30

// recentProposals counts the proposals created in the last hour.
func recentProposals(now time.Time) (int, error) {
	var n int
	err := dbJSON(`SELECT to_jsonb(count(*)) FROM proposals WHERE created_at > $1::timestamptz - interval '1 hour'`, &n, stamp(now))
	return n, err
}

// recentMails counts the mails queued in the last hour for proposals of one
// speaker email.
func recentMails(email string, now time.Time) (int, error) {
	var n int
	err := dbJSON(`SELECT to_jsonb(count(*)) FROM outbox o JOIN proposals p ON p.id = o.proposal_id JOIN speakers_map s ON s.id = p.speaker_id
WHERE s.email = $1 AND o.created_at > $2::timestamptz - interval '1 hour'`, &n, email, stamp(now))
	return n, err
}

// liveToken is the predicate for a usable edit token ($1 hash as hex, $2 now).
// Every statement repeats it: nothing trusts an earlier read.
const liveToken = `t.hash = decode($1, 'hex') AND t.purpose = 'edit' AND t.expires_at > $2::timestamptz AND p.status = 'submitted'`

// loadEditable returns the proposal an edit token opens, nil when the token
// is unknown, expired or its proposal is no longer submitted.
func loadEditable(tokHash string, now time.Time) (*editView, error) {
	var v *editView
	err := dbJSON(`SELECT COALESCE((SELECT to_jsonb(r) FROM (
  SELECT p.id, p.title, p.abstract, p.format, p.level, p.track, p.notes,
    COALESCE(s.email, '') AS email, COALESCE(s.name, '') AS name, COALESCE(s.bio, '') AS bio, COALESCE(s.links, '[]'::jsonb) AS links
  FROM tokens t JOIN proposals p ON p.id = t.proposal_id LEFT JOIN speakers_map s ON s.id = p.speaker_id
  WHERE `+liveToken+`) r), 'null'::jsonb)`, &v, tokHash, stamp(now))
	return v, err
}

// updateProposal saves an edit and queues the edit mail; false when the token
// is no longer live.
func updateProposal(tokHash string, in proposalInput, now time.Time) (bool, error) {
	var ok bool
	err := dbJSON(`WITH p AS (
  UPDATE proposals SET title = $3::text, abstract = $4::text, format = $5::text, level = $6::text, track = $7::text, notes = $8::text, updated_at = $2::timestamptz
  WHERE status = 'submitted' AND id = (SELECT t.proposal_id FROM tokens t JOIN proposals p ON p.id = t.proposal_id WHERE `+liveToken+`)
  RETURNING id, speaker_id, updated_at),
s AS (UPDATE speakers_map SET name = $9::text, bio = $10::text, links = $11::jsonb WHERE id = (SELECT speaker_id FROM p)),
m AS (INSERT INTO outbox (mail, proposal_id, ref, created_at)
  SELECT 'proposal-edited', id, to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US'), $2::timestamptz FROM p
  ON CONFLICT DO NOTHING RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM p))`, &ok, tokHash, stamp(now),
		in.Title, in.Abstract, in.Format, in.Level, in.Track, in.Notes, in.Name, in.Bio, linksJSON(in.Links))
	return ok, err
}

// withdrawProposal withdraws the proposal (freeing its slot) and deletes its
// edit tokens; false when the token is no longer live.
func withdrawProposal(tokHash string, now time.Time) (bool, error) {
	var ok bool
	err := dbJSON(`WITH p AS (
  UPDATE proposals SET status = 'withdrawn', updated_at = $2::timestamptz
  WHERE status = 'submitted' AND id = (SELECT t.proposal_id FROM tokens t JOIN proposals p ON p.id = t.proposal_id WHERE `+liveToken+`)
  RETURNING id),
d AS (DELETE FROM tokens WHERE proposal_id IN (SELECT id FROM p) AND purpose = 'edit' RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM p))`, &ok, tokHash, stamp(now))
	return ok, err
}
