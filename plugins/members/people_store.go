package main

import "errors"

// People on a membership. The payer's members row holds the plan; people have
// no sign-in of their own. Every write is scoped by the member id in SQL, so a
// person id of another membership changes no row. Lists never select sealed
// text: they only say whether a sealed value is there.

// maxPeople caps the people on one membership.
const maxPeople = 12

var (
	errPeopleFull = errors.New("too many people on this membership")
	errNoPerson   = errors.New("no such person on this membership")
)

type personConsent struct {
	Granted bool   `json:"granted"`
	Version int    `json:"version"`
	GivenAt string `json:"given_at"`
}

// person is one person on a membership, without any sealed value.
type person struct {
	ID           int64                    `json:"id"`
	MemberID     int64                    `json:"member_id"`
	TierID       *int64                   `json:"tier_id"`
	Name         string                   `json:"name"`
	DOB          *string                  `json:"dob"` // YYYY-MM-DD
	IsPayer      bool                     `json:"is_payer"`
	HasEmergency bool                     `json:"has_emergency"`
	HasMedical   bool                     `json:"has_medical"`
	Consents     map[string]personConsent `json:"consents"` // kind -> consent
	Answers      map[string]string        `json:"answers"`  // plain answers only
	Sealed       []string                 `json:"sealed"`   // keys that hold a sealed answer (presence only)
}

// sqlPeopleOf is every person of a member, in the order added, with consents,
// plain answers and the keys of sealed answers. Never selects sealed text.
// Argument: 1 member.
const sqlPeopleOf = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', p.id, 'member_id', p.member_id, 'tier_id', p.tier_id, 'name', p.name, ` +
	`'dob', to_char(p.dob, 'YYYY-MM-DD'), 'is_payer', p.is_payer, 'has_emergency', p.emergency_sealed IS NOT NULL, 'has_medical', p.medical_sealed IS NOT NULL, ` +
	`'consents', coalesce((SELECT jsonb_object_agg(c.kind, jsonb_build_object('granted', c.granted, 'version', c.version, 'given_at', c.given_at)) FROM consents_people c WHERE c.person_id = p.id), '{}'::jsonb), ` +
	`'answers', coalesce((SELECT jsonb_object_agg(a.field_key, a.value) FROM person_answers a WHERE a.person_id = p.id AND a.value IS NOT NULL), '{}'::jsonb), ` +
	`'sealed', coalesce((SELECT jsonb_agg(a.field_key ORDER BY a.field_key) FROM person_answers a WHERE a.person_id = p.id AND a.sealed IS NOT NULL), '[]'::jsonb)) ORDER BY p.id), '[]'::jsonb) ` +
	`FROM people p WHERE p.member_id = $1::bigint`

// sqlPayerAnswers is the payer-scope answers of a membership (no person): the
// plain ones by key, and the keys of sealed ones. Argument: 1 member.
const sqlPayerAnswers = `SELECT jsonb_build_object(` +
	`'answers', coalesce((SELECT jsonb_object_agg(a.field_key, a.value) FROM person_answers a WHERE a.member_id = $1::bigint AND a.person_id IS NULL AND a.value IS NOT NULL), '{}'::jsonb), ` +
	`'sealed', coalesce((SELECT jsonb_agg(a.field_key ORDER BY a.field_key) FROM person_answers a WHERE a.member_id = $1::bigint AND a.person_id IS NULL AND a.sealed IS NOT NULL), '[]'::jsonb))`

// sqlInsertPerson adds a person unless the membership already holds the cap,
// and answers {id} or {}. Arguments: 1 member, 2 name, 3 date of birth or
// null, 4 tier id or null, 5 is payer, 6 now, 7 cap.
const sqlInsertPerson = `WITH p AS (INSERT INTO people (member_id, name, dob, tier_id, is_payer, created_at, updated_at) ` +
	`SELECT $1::bigint, $2::text, $3::date, $4::bigint, $5::boolean, $6::timestamptz, $6::timestamptz ` +
	`WHERE (SELECT count(*) FROM people WHERE member_id = $1::bigint) < $7::int RETURNING id) ` +
	`SELECT coalesce((SELECT jsonb_build_object('id', id) FROM p), '{}'::jsonb)`

// sqlUpdatePerson changes name, date of birth and tier of a person of the
// member. Arguments: 1 member, 2 person, 3 name, 4 date of birth or null,
// 5 tier id or null, 6 now.
const sqlUpdatePerson = `UPDATE people SET name = $3::text, dob = $4::date, tier_id = $5::bigint, updated_at = $6::timestamptz ` +
	`WHERE id = $2::bigint AND member_id = $1::bigint`

// sqlSetPersonEmergency and sqlSetPersonMedical store a sealed value (null
// clears it). Arguments: 1 member, 2 person, 3 sealed text or null, 4 now.
const (
	sqlSetPersonEmergency = `UPDATE people SET emergency_sealed = $3::text, updated_at = $4::timestamptz WHERE id = $2::bigint AND member_id = $1::bigint`
	sqlSetPersonMedical   = `UPDATE people SET medical_sealed = $3::text, updated_at = $4::timestamptz WHERE id = $2::bigint AND member_id = $1::bigint`
)

// sqlDeletePerson removes a person of the member; answers and consents follow.
// Arguments: 1 member, 2 person.
const sqlDeletePerson = `DELETE FROM people WHERE id = $2::bigint AND member_id = $1::bigint`

// sqlUpsertAnswer stores one answer, plain ($4) or sealed ($5), of a person of
// the member, or a payer-scope answer when $2 is null. Changes no row when the
// person is not the member's. Arguments: 1 member, 2 person or null, 3 key,
// 4 plain value or null, 5 sealed text or null.
const sqlUpsertAnswer = `INSERT INTO person_answers (member_id, person_id, field_key, value, sealed) ` +
	`SELECT $1::bigint, $2::bigint, $3::text, $4::text, $5::text ` +
	`WHERE $2::bigint IS NULL OR EXISTS (SELECT 1 FROM people WHERE id = $2::bigint AND member_id = $1::bigint) ` +
	`ON CONFLICT (member_id, coalesce(person_id, 0), field_key) DO UPDATE SET value = EXCLUDED.value, sealed = EXCLUDED.sealed`

// sqlDeleteAnswer drops one answer. Arguments: 1 member, 2 person or null, 3 key.
const sqlDeleteAnswer = `DELETE FROM person_answers WHERE member_id = $1::bigint AND person_id IS NOT DISTINCT FROM $2::bigint AND field_key = $3::text`

// sqlUpsertConsent records a consent of a person of the member, given by the
// member. Changes no row when the person is not the member's. Arguments:
// 1 member, 2 person, 3 kind, 4 granted, 5 version, 6 now.
const sqlUpsertConsent = `INSERT INTO consents_people (person_id, kind, granted, version, given_at, given_by) ` +
	`SELECT p.id, $3::text, $4::boolean, $5::int, $6::timestamptz, $1::bigint FROM people p WHERE p.id = $2::bigint AND p.member_id = $1::bigint ` +
	`ON CONFLICT (person_id, kind) DO UPDATE SET granted = EXCLUDED.granted, version = EXCLUDED.version, given_at = EXCLUDED.given_at, given_by = EXCLUDED.given_by`

// peopleOf lists the people of a membership, the payer first when there is one.
func peopleOf(memberID int64) ([]person, error) {
	var ps []person
	if err := dbJSON(sqlPeopleOf, &ps, memberID); err != nil {
		return nil, err
	}
	return ps, nil
}

// payerAnswers reads the payer-scope answers of a membership.
func payerAnswers(memberID int64) (answers map[string]string, sealed []string, err error) {
	var doc struct {
		Answers map[string]string `json:"answers"`
		Sealed  []string          `json:"sealed"`
	}
	if err := dbJSON(sqlPayerAnswers, &doc, memberID); err != nil {
		return nil, nil, err
	}
	return doc.Answers, doc.Sealed, nil
}

// nullStr is "" as SQL null.
func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// addPerson adds a person and answers the id; errPeopleFull at the cap.
func addPerson(memberID int64, name string, dob *string, tierID *int64, isPayer bool) (int64, error) {
	var d any
	if dob != nil {
		d = nullStr(*dob)
	}
	var res struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlInsertPerson, &res, memberID, name, d, tierID, isPayer, timeArg(now()), maxPeople); err != nil {
		return 0, err
	}
	if res.ID == 0 {
		return 0, errPeopleFull
	}
	return res.ID, nil
}

// savePerson changes name, date of birth and tier; errNoPerson when the id is
// not on the membership.
func savePerson(memberID, id int64, name string, dob *string, tierID *int64) error {
	var d any
	if dob != nil {
		d = nullStr(*dob)
	}
	n, err := dbExecN(sqlUpdatePerson, memberID, id, name, d, tierID, timeArg(now()))
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoPerson
	}
	return nil
}

// setPersonSealed stores the sealed emergency contact or medical note
// ("" clears it); field is "emergency" or "medical".
func setPersonSealed(memberID, id int64, field, sealed string) error {
	q := sqlSetPersonMedical
	if field == "emergency" {
		q = sqlSetPersonEmergency
	}
	n, err := dbExecN(q, memberID, id, nullStr(sealed), timeArg(now()))
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoPerson
	}
	return nil
}

// removePerson deletes a person; errNoPerson when the id is not on the membership.
func removePerson(memberID, id int64) error {
	n, err := dbExecN(sqlDeletePerson, memberID, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoPerson
	}
	return nil
}

// saveAnswer stores a plain answer, or a sealed one when sealed is not empty;
// personID nil is a payer-scope answer.
func saveAnswer(memberID int64, personID *int64, key, value, sealed string) error {
	var plain any
	if sealed == "" {
		plain = value
	}
	n, err := dbExecN(sqlUpsertAnswer, memberID, personID, key, plain, nullStr(sealed))
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoPerson
	}
	return nil
}

// deleteAnswer drops an answer; personID nil is a payer-scope answer.
func deleteAnswer(memberID int64, personID *int64, key string) error {
	return dbExec(sqlDeleteAnswer, memberID, personID, key)
}

// saveConsent records a consent of a person; errNoPerson when the id is not
// on the membership.
func saveConsent(memberID, personID int64, kind string, granted bool, version int) error {
	n, err := dbExecN(sqlUpsertConsent, memberID, personID, kind, granted, version, timeArg(now()))
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoPerson
	}
	return nil
}
