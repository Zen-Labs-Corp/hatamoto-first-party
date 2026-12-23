package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Each form definition is sent once, not once per response: a person with
// many responses would otherwise pass the 1 MiB query cap.
//
// Mail is matched by address, since the queue has no person column; it is left
// out when another person shares the address.
//
// The export holds no link token hash, no person key and no mail body: a
// queued form link carries a live link.
//
// $1 person id, $2 user id, $3 now. Logs 'export' (person_id) and gathers every
// kept row about the person; null when the person is unknown.
const sqlExport = `WITH p AS (SELECT * FROM pti_people WHERE id = $1::bigint),
 rs AS (SELECT r.* FROM pti_responses r WHERE r.person IN (SELECT id FROM p)),
 l AS (INSERT INTO pti_access_log (user_id, person_id, action, at) SELECT $2, id, 'export', $3::timestamptz FROM p RETURNING 1)
SELECT coalesce((SELECT jsonb_build_object(
  'person', jsonb_build_object('name', p.name, 'email', p.email, 'created_at', p.created_at, 'last_seen_at', p.last_seen_at),
  'responses', coalesce((SELECT jsonb_agg(jsonb_build_object('row', to_jsonb(rs), 'form', f.title,
      'saved', coalesce((SELECT jsonb_object_agg(s.step::text, s.sealed) FROM pti_response_steps s WHERE s.response = rs.id), '{}'::jsonb)) ORDER BY rs.id)
    FROM rs JOIN pti_forms f ON f.id = rs.form), '[]'::jsonb),
  'definitions', coalesce((SELECT jsonb_agg(jsonb_build_object('form', v.form, 'version', v.version, 'definition', v.definition))
    FROM pti_form_versions v WHERE (v.form, v.version) IN (SELECT form, form_version FROM rs)), '[]'::jsonb),
  'consents', coalesce((SELECT jsonb_agg(to_jsonb(c) ORDER BY c.signed_at, c.text_key) FROM pti_consents c WHERE c.person = p.id OR c.response IN (SELECT id FROM rs)), '[]'::jsonb),
  'links', coalesce((SELECT jsonb_agg(jsonb_build_object('response', k.response, 'kind', k.kind, 'expires_at', k.expires_at, 'created_at', k.created_at) ORDER BY k.id)
    FROM pti_links k WHERE k.response IN (SELECT id FROM rs)), '[]'::jsonb),
  'mail', coalesce((SELECT jsonb_agg(jsonb_build_object('kind', m.kind, 'subject', m.subject, 'created_at', m.created_at) ORDER BY m.id)
    FROM pti_mail_queue m WHERE p.email <> '' AND m."to" = p.email
      AND NOT EXISTS (SELECT 1 FROM pti_people o WHERE o.email = p.email AND o.id <> p.id)), '[]'::jsonb),
  'access_log', coalesce((SELECT jsonb_agg(jsonb_build_object('user_id', a.user_id, 'action', a.action, 'response_id', a.response_id, 'at', a.at) ORDER BY a.id)
    FROM pti_access_log a WHERE a.person_id = p.id OR a.response_id IN (SELECT id FROM rs)), '[]'::jsonb))
 FROM p), 'null'::jsonb)`

// exportRaw is what sqlExport returns: sealed steps and definitions still to
// be opened.
type exportRaw struct {
	Person    map[string]any   `json:"person"`
	Responses []exportRawResp  `json:"responses"`
	Defs      []exportRawDef   `json:"definitions"`
	Consents  []map[string]any `json:"consents"`
	Links     []map[string]any `json:"links"`
	Mail      []map[string]any `json:"mail"`
	AccessLog []map[string]any `json:"access_log"`
}

// exportRawResp is one response of exportRaw.
type exportRawResp struct {
	Row   map[string]any `json:"row"`
	Form  string         `json:"form"`
	Saved map[int]string `json:"saved"`
}

// exportRawDef is one form version definition of exportRaw.
type exportRawDef struct {
	Form    float64    `json:"form"`
	Version float64    `json:"version"`
	Def     definition `json:"definition"`
}

// exportDoc is the export: everything kept about one person, answers opened
// and labelled.
type exportDoc struct {
	Person    map[string]any   `json:"person"`
	Responses []exportResponse `json:"responses"`
	Consents  []map[string]any `json:"consents"`
	Links     []map[string]any `json:"links"`
	Mail      []map[string]any `json:"mail"`
	AccessLog []map[string]any `json:"access_log"`
}

// exportResponse is one response of the export with its opened answers.
type exportResponse struct {
	Row        map[string]any `json:"response"`
	Form       string         `json:"form"`
	Steps      []stepView     `json:"steps"`
	Unreadable int            `json:"unreadable,omitempty"`
}

// cell is a value of a jsonb row as text; null is empty.
func cell(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return fmt.Sprintf("%.0f", v)
	default:
		return fmt.Sprint(v)
	}
}

// exportText renders the export as readable text, the copy box next to the
// JSON.
func exportText(d exportDoc) string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	line("Person")
	line("Name: %s", cell(d.Person, "name"))
	line("Email: %s", cell(d.Person, "email"))
	line("Kept since: %s", cell(d.Person, "created_at"))
	line("Last seen: %s", cell(d.Person, "last_seen_at"))
	for _, r := range d.Responses {
		line("")
		line("Form %s (response %s)", r.Form, cell(r.Row, "id"))
		line("Status: %s", cell(r.Row, "status"))
		line("Appointment: %s", cell(r.Row, "appointment_at"))
		line("Submitted: %s", cell(r.Row, "submitted_at"))
		line("Keep until: %s", cell(r.Row, "keep_until"))
		for _, st := range r.Steps {
			line("%s", st.Title)
			for _, a := range st.Answers {
				line("  %s: %s", a.Label, a.Value)
			}
		}
		if r.Unreadable > 0 {
			line("Steps that could not be opened: %d", r.Unreadable)
		}
	}
	line("")
	line("Consents")
	for _, c := range d.Consents {
		line("%s v%s: typed %q (%s) at %s, news %s", cell(c, "text_key"), cell(c, "version"), cell(c, "typed_name"), cell(c, "signer"), cell(c, "signed_at"), cell(c, "marketing"))
	}
	line("")
	line("Links")
	for _, k := range d.Links {
		line("%s link for response %s, expires %s", cell(k, "kind"), cell(k, "response"), cell(k, "expires_at"))
	}
	line("")
	line("Queued mail")
	for _, m := range d.Mail {
		line("%s: %s (%s)", cell(m, "kind"), cell(m, "subject"), cell(m, "created_at"))
	}
	line("")
	line("Access log")
	for _, a := range d.AccessLog {
		line("%s %s response %s at %s", cell(a, "user_id"), cell(a, "action"), cell(a, "response_id"), cell(a, "at"))
	}
	return b.String()
}

// serveExport answers everything kept about one person, owner only. The
// reply is the source of the copy box; nothing is downloaded.
func serveExport(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var raw *exportRaw
	if err := dbJSON(sqlExport, &raw, id, r.User.ID, now().UTC().Format(time.RFC3339Nano)); err != nil {
		logLine("export failed code=" + hostCode(err))
		return unavailable()
	}
	if raw == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	doc := exportDoc{Person: raw.Person, Consents: raw.Consents, Links: raw.Links, Mail: raw.Mail, AccessLog: raw.AccessLog, Responses: []exportResponse{}}
	defs := map[[2]float64]definition{}
	for _, d := range raw.Defs {
		defs[[2]float64{d.Form, d.Version}] = d.Def
	}
	for _, rr := range raw.Responses {
		rid, _ := rr.Row["id"].(float64)
		form, _ := rr.Row["form"].(float64)
		version, _ := rr.Row["form_version"].(float64)
		opened, bad := openSteps(int64(rid), rr.Saved)
		doc.Responses = append(doc.Responses, exportResponse{Row: rr.Row, Form: rr.Form, Steps: answerSteps(defs[[2]float64{form, version}], opened), Unreadable: bad})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "export": doc, "text": exportText(doc)})
}
