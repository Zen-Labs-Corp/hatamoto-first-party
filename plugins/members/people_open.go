package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// Office access to sealed details of people. Opening a value is a role check
// first (sensitive_roles, 403 before any database call), then one statement
// that writes the seal_opens row and loads the sealed text together, so no
// value is opened without a row. Plaintext is only ever in the JSON response
// of the call that opened it.

// mayOpenSensitive reports whether the user may open sealed details.
func mayOpenSensitive(u *sdk.HTTPUser, s settings) bool { return allow(u, s.sensitiveRoles()) }

// sqlLoggedSealed loads the sealed text of one detail of a person ($2: emergency,
// medical or the key of a sealed answer) and logs the opening in the same
// statement; a person with nothing sealed there logs nothing and answers null.
// Arguments: 1 person, 2 field, 3 user id, 4 now.
const sqlLoggedSealed = `WITH p AS (SELECT p.id, CASE WHEN $2::text = 'emergency' THEN p.emergency_sealed WHEN $2::text = 'medical' THEN p.medical_sealed ` +
	`ELSE (SELECT a.sealed FROM person_answers a WHERE a.person_id = p.id AND a.field_key = $2::text) END AS sealed FROM people p WHERE p.id = $1::bigint), ` +
	`l AS (INSERT INTO seal_opens (user_id, person_id, field, action, at) SELECT $3::text, id, $2::text, 'open', $4::timestamptz FROM p WHERE sealed IS NOT NULL RETURNING id) ` +
	`SELECT coalesce((SELECT jsonb_build_object('sealed', sealed) FROM p WHERE sealed IS NOT NULL), 'null'::jsonb)`

// sqlPersonOwner is the membership a person is on. Argument: 1 person.
const sqlPersonOwner = `SELECT coalesce((SELECT jsonb_build_object('member_id', member_id) FROM people WHERE id = $1::bigint), 'null'::jsonb)`

// servePersonAdminAction answers POST /admin/members?view=person_open and
// ?view=person_answers.
func servePersonAdminAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logWarn("admin: people settings " + hostCode(err))
		return unavailable()
	}
	if first(r.Query["view"]) == "person_open" {
		return servePersonOpen(r, s)
	}
	return servePersonAnswer(r, s)
}

// officeField finds a registration question of each person by key.
func officeField(s settings, key string) (directoryField, bool) {
	for _, f := range normaliseFields(s.DirectoryFields).registration(scopeEachPerson) {
		if f.Key == key {
			return f, true
		}
	}
	return directoryField{}, false
}

func servePersonOpen(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
	if !mayOpenSensitive(r.User, s) {
		return forbidden()
	}
	var in struct {
		ID    int64  `json:"id"`
		Field string `json:"field"`
	}
	if res := adminBody(r, &in); res != nil {
		return *res
	}
	if in.ID < 1 {
		return badRequest("bad request")
	}
	if in.Field != "emergency" && in.Field != "medical" {
		if f, ok := officeField(s, in.Field); !ok || !f.Sensitive {
			return badRequest("bad field")
		}
	}
	var res *struct {
		Sealed string `json:"sealed"`
	}
	if err := dbJSON(sqlLoggedSealed, &res, in.ID, in.Field, r.User.ID, timeArg(now())); err != nil {
		logWarn("admin: person open " + hostCode(err))
		return unavailable()
	}
	if res == nil {
		return failReply(http.StatusNotFound, "nothing on file")
	}
	plain, ok := openValue(res.Sealed, sealContext("person", in.ID, in.Field))
	if !ok {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "state": "cannot_open"})
	}
	out := map[string]any{"ok": true, "state": "open", "value": plain}
	if in.Field == "emergency" {
		var c struct {
			Name  string `json:"name"`
			Phone string `json:"phone"`
		}
		if json.Unmarshal([]byte(plain), &c) == nil {
			out["emergency"] = c
		}
	}
	return jsonReply(http.StatusOK, out)
}

// servePersonAnswer lets the office answer a question marked office_only for a
// person. A sensitive answer is sealed, and only sensitive roles may write it.
func servePersonAnswer(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
	var in struct {
		ID    int64  `json:"id"`
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if res := adminBody(r, &in); res != nil {
		return *res
	}
	f, ok := officeField(s, in.Key)
	in.Value = strings.TrimSpace(in.Value)
	if in.ID < 1 || !ok || !f.OfficeOnly {
		return badRequest("bad request")
	}
	if in.Value != "" {
		if in.Value, ok = cleanListingValue(f, in.Value); !ok {
			return badRequest("bad value")
		}
	}
	if f.Sensitive && !mayOpenSensitive(r.User, s) {
		return forbidden()
	}
	var owner *struct {
		MemberID int64 `json:"member_id"`
	}
	if err := dbJSON(sqlPersonOwner, &owner, in.ID); err != nil {
		logWarn("admin: person answer " + hostCode(err))
		return unavailable()
	}
	if owner == nil {
		return failReply(http.StatusNotFound, "no such person")
	}
	a := answerInput{key: f.Key, value: in.Value, sensitive: f.Sensitive, clear: in.Value == ""}
	if err := storeAnswer(owner.MemberID, &in.ID, "person", in.ID, a); err != nil {
		logWarn("admin: person answer " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
