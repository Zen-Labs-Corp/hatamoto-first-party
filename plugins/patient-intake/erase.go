package main

import (
	"fmt"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// dutyText is the 400 an erase without the tick gets.
const dutyText = "Tick that you have checked your own duty to keep records first. The plugin cannot judge it."

// $1 person id, $2 user id, $3 now. Logs 'erase' (person_id), then deletes the
// consents, the responses (steps and links cascade), the queued receipt and
// form link mail to the person's email and the person, in one statement. The
// access log is never touched. The mail queue has no person column, so mail is
// matched by address; when another person shares the address the mail cannot be
// told apart and stays (it goes out or is dropped by the upkeep).
const sqlErase = `WITH p AS (SELECT id, email FROM pti_people WHERE id = $1::bigint),
 r AS (SELECT id FROM pti_responses WHERE person IN (SELECT id FROM p)),
 l AS (INSERT INTO pti_access_log (user_id, person_id, action, at) SELECT $2, id, 'erase', $3::timestamptz FROM p RETURNING 1),
 c AS (DELETE FROM pti_consents WHERE person IN (SELECT id FROM p) OR response IN (SELECT id FROM r) RETURNING 1),
 d AS (DELETE FROM pti_responses WHERE id IN (SELECT id FROM r) RETURNING 1),
 m AS (DELETE FROM pti_mail_queue WHERE kind IN ('receipt', 'form_link') AND "to" <> '' AND "to" IN (SELECT email FROM p WHERE NOT EXISTS (SELECT 1 FROM pti_people o WHERE o.email = p.email AND o.id <> p.id)) RETURNING 1),
 x AS (DELETE FROM pti_people WHERE id IN (SELECT id FROM p) RETURNING 1)
SELECT jsonb_build_object('people', (SELECT count(*) FROM x), 'responses', (SELECT count(*) FROM d),
  'consents', (SELECT count(*) FROM c), 'mail', (SELECT count(*) FROM m), 'logged', (SELECT count(*) FROM l))`

// eraseBody is the body of POST people/{id}/erase.
type eraseBody struct {
	DutyChecked bool `json:"duty_checked"`
}

// serveErase deletes everything kept about one person, owner only, after the
// owner ticked that the duty to keep records was checked.
func serveErase(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var b eraseBody
	if msg := decodeBody(r, &b, maxBodyBytes); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if !b.DutyChecked {
		return failReply(http.StatusBadRequest, dutyText)
	}
	var res struct {
		People    int `json:"people"`
		Responses int `json:"responses"`
		Consents  int `json:"consents"`
	}
	if err := dbJSON(sqlErase, &res, id, r.User.ID, now().UTC().Format(time.RFC3339Nano)); err != nil {
		logLine("erase failed code=" + hostCode(err))
		return unavailable()
	}
	if res.People == 0 {
		return failReply(http.StatusNotFound, "not found")
	}
	logLine(fmt.Sprintf("erase person=%d responses=%d", id, res.Responses))
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "erased": map[string]int{"responses": res.Responses, "consents": res.Consents}})
}
