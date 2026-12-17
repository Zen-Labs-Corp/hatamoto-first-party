package main

import "errors"

// submitterSQL reads the submitter of a posted entry (D1): the approved claim
// of method submission with the lowest slot, on an entry that has an expiry
// row. A directory entry (no expiry row) has none.
const submitterSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', c.id, 'email', c.email)
FROM lst_claims k JOIN lst_contributors c ON c.id = k.contributor_id JOIN lst_entry_expiry x ON x.entity_id = k.entity_id
WHERE k.entity_id = $1::text AND k.method = 'submission' AND k.status = 'approved' ORDER BY k.slot LIMIT 1), 'null'::jsonb)`

// submitter is the contributor who posted an entry and receives its responses.
type submitter struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

// submitterOf returns the submitter of a posted entry, or nil when the entry
// has none or the address is not valid.
func submitterOf(entityID string) (*submitter, error) {
	var sub submitter
	if err := dbJSON(submitterSQL, &sub, entityID); err != nil {
		if errors.Is(err, errNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if sub.ID == 0 || !validEmail(sub.Email) {
		return nil, nil
	}
	return &sub, nil
}
