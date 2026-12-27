package main

import (
	"net/http"
	"sort"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/instructors", serveInstructors)
	adminRoute("POST /admin/instructors", serveInstructorSave)
}

// The email an instructor's register link goes to is kept here, never on the
// instructor entry the public site shows.
const instructorEmailsSQL = `SELECT COALESCE(jsonb_object_agg(instructor_id, email), '{}'::jsonb) FROM cb_instructor_emails`

const instructorEmailSaveSQL = `INSERT INTO cb_instructor_emails (instructor_id, email, updated_at) VALUES ($1::text, $2::text, now()) ` +
	`ON CONFLICT ON CONSTRAINT cb_instructor_emails_pkey DO UPDATE SET email = EXCLUDED.email, updated_at = now()`

const instructorEmailDeleteSQL = `DELETE FROM cb_instructor_emails WHERE instructor_id = $1::text`

// serveInstructors is GET /admin/instructors: every instructor entry with the
// email its register link goes to ("" when none), sorted by name.
func serveInstructors(r sdk.HTTPRequest) sdk.HTTPResponse {
	list, err := listEntries(instructorSchema)
	if err != nil {
		logStep("instructors", err)
		return unavailable()
	}
	var emails map[string]string
	if err := dbJSON(instructorEmailsSQL, &emails); err != nil {
		logStep("instructors", err)
		return unavailable()
	}
	rows := make([]map[string]string, 0, len(list))
	for _, e := range list {
		rows = append(rows, map[string]string{"id": e.ID, "name": e.Name, "email": emails[e.ID]})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i]["name"]) < strings.ToLower(rows[j]["name"])
	})
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "instructors": rows})
}

type instructorEmailIn struct {
	InstructorID string `json:"instructor_id"`
	Email        string `json:"email"`
}

// serveInstructorSave is POST /admin/instructors: the register email of one
// instructor entry. An empty email removes it.
func serveInstructorSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in instructorEmailIn
	if !decodeBody(r, &in) || in.InstructorID == "" || len(in.InstructorID) > 64 {
		return badRequest()
	}
	email := strings.TrimSpace(in.Email)
	if email != "" {
		var ok bool
		if email, ok = normEmail(email); !ok {
			return failReply(http.StatusBadRequest, "that email does not look right")
		}
	}
	_, found, err := resolveEntry(instructorSchema, in.InstructorID)
	if err != nil {
		logStep("instructors", err)
		return unavailable()
	}
	if !found {
		return failReply(http.StatusNotFound, "unknown instructor")
	}
	if email == "" {
		err = dbExec(instructorEmailDeleteSQL, in.InstructorID)
	} else {
		err = dbExec(instructorEmailSaveSQL, in.InstructorID, email)
	}
	if err != nil {
		return writeError(err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
