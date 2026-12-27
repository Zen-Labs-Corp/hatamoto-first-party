package main

import (
	"encoding/json"
	"strconv"
)

// The member's own download opens the sealed details of the people on their
// own membership: they are the member's data. Only rows of this member are
// read, and the read writes the seal_opens rows (action export) in the same
// statement. Plaintext is only in the document sent back to that member.

// sqlLoggedOwnSealed loads the sealed built-ins and sealed answers of one
// membership and logs one row per person that has any (person 0 for the
// payer-scope answers). Arguments: 1 member, 2 log user id, 3 now.
const sqlLoggedOwnSealed = `WITH ppl AS (SELECT p.id, p.emergency_sealed, p.medical_sealed FROM people p WHERE p.member_id = $1::bigint), ` +
	`ans AS (SELECT a.person_id, a.field_key, a.sealed FROM person_answers a WHERE a.member_id = $1::bigint AND a.sealed IS NOT NULL), ` +
	`l AS (INSERT INTO seal_opens (user_id, person_id, field, action, at) SELECT $2::text, x.person_id, x.field, 'export', $3::timestamptz FROM (` +
	`SELECT id AS person_id, 'all' AS field FROM ppl WHERE emergency_sealed IS NOT NULL OR medical_sealed IS NOT NULL OR EXISTS (SELECT 1 FROM ans WHERE ans.person_id = ppl.id) ` +
	`UNION ALL SELECT 0::bigint, 'payer' WHERE EXISTS (SELECT 1 FROM ans WHERE ans.person_id IS NULL)) x RETURNING id) ` +
	`SELECT jsonb_build_object('people', coalesce((SELECT jsonb_agg(jsonb_build_object('id', id, 'emergency', emergency_sealed, 'medical', medical_sealed) ORDER BY id) FROM ppl), '[]'::jsonb), ` +
	`'answers', coalesce((SELECT jsonb_agg(jsonb_build_object('person_id', person_id, 'key', field_key, 'sealed', sealed)) FROM ans), '[]'::jsonb))`

// openOwnSealed puts the opened details of the member's own people into the
// export document: emergency_contact and medical_notes on each person, and the
// value of each sealed answer. A value that cannot be opened says so. Any
// failure leaves the document as it was: the sealed markers stay.
func openOwnSealed(memberID int64, doc json.RawMessage) json.RawMessage {
	var export map[string]json.RawMessage
	if json.Unmarshal(doc, &export) != nil {
		return doc
	}
	var people []map[string]any
	var answers []map[string]any
	if json.Unmarshal(export["people"], &people) != nil || json.Unmarshal(export["person_answers"], &answers) != nil {
		return doc
	}
	sealedAnswers := false
	for _, a := range answers {
		sealedAnswers = sealedAnswers || a["sealed"] == true
	}
	if len(people) == 0 && !sealedAnswers {
		return doc
	}
	var sealed struct {
		People []struct {
			ID        int64   `json:"id"`
			Emergency *string `json:"emergency"`
			Medical   *string `json:"medical"`
		} `json:"people"`
		Answers []struct {
			PersonID *int64 `json:"person_id"`
			Key      string `json:"key"`
			Sealed   string `json:"sealed"`
		} `json:"answers"`
	}
	if err := dbJSON(sqlLoggedOwnSealed, &sealed, memberID, "member:"+strconv.FormatInt(memberID, 10), timeArg(now())); err != nil {
		logWarn("export: sealed " + hostCode(err))
		return doc
	}
	const cannotOpen = "cannot be opened"
	byID := map[int64]map[string]any{}
	for _, p := range people {
		if id, ok := p["id"].(float64); ok {
			byID[int64(id)] = p
		}
	}
	for _, sp := range sealed.People {
		p := byID[sp.ID]
		if p == nil {
			continue
		}
		if sp.Medical != nil {
			v, ok := openValue(*sp.Medical, sealContext("person", sp.ID, "medical"))
			if !ok {
				v = cannotOpen
			}
			p["medical_notes"] = v
		}
		if sp.Emergency != nil {
			v, ok := openValue(*sp.Emergency, sealContext("person", sp.ID, "emergency"))
			var c struct {
				Name  string `json:"name"`
				Phone string `json:"phone"`
			}
			switch {
			case !ok:
				p["emergency_contact"] = cannotOpen
			case json.Unmarshal([]byte(v), &c) == nil:
				p["emergency_contact"] = map[string]string{"name": c.Name, "phone": c.Phone}
			default:
				p["emergency_contact"] = v
			}
		}
	}
	values := map[string]string{} // person id (0 = payer) and key -> plaintext
	for _, sa := range sealed.Answers {
		var owner int64
		kind := "member"
		if sa.PersonID != nil {
			owner, kind = *sa.PersonID, "person"
		} else {
			owner = memberID
		}
		v, ok := openValue(sa.Sealed, sealContext(kind, owner, sa.Key))
		if !ok {
			v = cannotOpen
		}
		id := int64(0)
		if sa.PersonID != nil {
			id = *sa.PersonID
		}
		values[strconv.FormatInt(id, 10)+":"+sa.Key] = v
	}
	for _, a := range answers {
		if a["sealed"] != true {
			continue
		}
		id := int64(0)
		if f, ok := a["person_id"].(float64); ok {
			id = int64(f)
		}
		key, _ := a["field_key"].(string)
		if v, ok := values[strconv.FormatInt(id, 10)+":"+key]; ok {
			delete(a, "sealed")
			a["value"] = v
		}
	}
	pb, err1 := json.Marshal(people)
	ab, err2 := json.Marshal(answers)
	if err1 != nil || err2 != nil {
		return doc
	}
	export["people"], export["person_answers"] = pb, ab
	out, err := json.Marshal(export)
	if err != nil {
		return doc
	}
	return out
}
