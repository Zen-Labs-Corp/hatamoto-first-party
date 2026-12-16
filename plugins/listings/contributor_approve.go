package main

import "errors"

// maxApproveTries is how often an approval retries when a concurrent approval
// took the slot it picked.
const maxApproveTries = 3

// approveSQL moves a pending or waiting claim to approved in the lowest free
// slot of its entry and marks the entry claimed, in one statement. The host
// runs one statement per call and refuses advisory locks, so a count-then-update
// would race under READ COMMITTED. Two statements that pick the same slot meet
// at the unique index lst_claims_slot_idx: the loser fails and retries. Slots
// are 1..max, so an entry never has more than max approved claims.
const approveSQL = `WITH cl AS (SELECT entity_id FROM lst_claims WHERE id = $1::bigint AND status IN ('pending', 'waiting')),
free AS (SELECT s FROM generate_series(1, $2::int) s
  WHERE s NOT IN (SELECT slot FROM lst_claims WHERE entity_id = (SELECT entity_id FROM cl) AND slot IS NOT NULL)
  ORDER BY s LIMIT 1),
up AS (UPDATE lst_claims SET status = 'approved', slot = (SELECT s FROM free), decided_by = $3::text, decided_at = now(), updated_at = now(), attempts = 0, locked_until = NULL
  WHERE id = $1::bigint AND status IN ('pending', 'waiting') AND EXISTS (SELECT 1 FROM free) RETURNING entity_id),
ent AS (UPDATE lst_entries SET claimed = true WHERE entity_id IN (SELECT entity_id FROM up) RETURNING 1)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM up), 'claim', EXISTS (SELECT 1 FROM cl), 'free', EXISTS (SELECT 1 FROM free))`

const revokeSQL = `UPDATE lst_claims SET status = 'revoked', slot = NULL, decided_by = $2::text, decided_at = now(), updated_at = now()
WHERE entity_id = $1::text AND status = 'approved' AND id <> $3::bigint`

const resyncSQL = `UPDATE lst_entries SET claimed = EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND status = 'approved') WHERE entity_id = $1::text`

const hasApprovedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND status = 'approved'))`

const managersSQL = `SELECT coalesce(jsonb_agg(c.email ORDER BY k.slot), '[]'::jsonb)
FROM lst_claims k JOIN lst_contributors c ON c.id = k.contributor_id WHERE k.entity_id = $1::text AND k.status = 'approved'`

// approveClaim approves claim id in a free slot 1..max. ok is false when
// nothing changed: full when the entry has no free slot, neither when the
// claim is no longer pending or waiting. decidedBy is "" for an automatic
// approval.
func approveClaim(id int64, max int, decidedBy string) (ok, full bool, err error) {
	for range maxApproveTries {
		var res struct {
			OK    bool `json:"ok"`
			Claim bool `json:"claim"`
			Free  bool `json:"free"`
		}
		if err = dbJSON(approveSQL, &res, id, max, decidedBy); err != nil {
			continue // a concurrent approval took the slot
		}
		return res.OK, res.Claim && !res.Free, nil
	}
	return false, false, err
}

// revokeClaims revokes every approved claim of the entry except exceptID (0 for
// none) and re-derives the entry's claimed mark.
func revokeClaims(entityID string, exceptID int64, decidedBy string) error {
	if err := dbExec(revokeSQL, entityID, decidedBy, exceptID); err != nil {
		return err
	}
	return resyncClaimed(entityID)
}

// resyncClaimed sets claimed from the approved claims of the entry.
func resyncClaimed(entityID string) error {
	return dbExec(resyncSQL, entityID)
}

// hasApproved reports whether any approved claim holds the entry.
func hasApproved(entityID string) (bool, error) {
	var has bool
	if err := dbJSON(hasApprovedSQL, &has, entityID); err != nil {
		return false, err
	}
	return has, nil
}

// managersOf returns the addresses of the entry's approved managers in slot
// order. An empty list is no manager.
func managersOf(entityID string) ([]string, error) {
	var emails []string
	if err := dbJSON(managersSQL, &emails, entityID); err != nil && !errors.Is(err, errNoRows) {
		return nil, err
	}
	return emails, nil
}
