package main

import (
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// serveResourceList is GET /admin/resources for owner and editor: the rooms.
func serveResourceList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var rows []resourceView
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'name', name, 'kind', kind,
    'active', active, 'sort', sort) ORDER BY sort, name, id), '[]'::jsonb)
  FROM (SELECT * FROM sbk_resources ORDER BY sort, name, id LIMIT 200) x`, &rows); err != nil {
		return unavailable()
	}
	if rows == nil {
		rows = []resourceView{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "resources": rows})
}

type resourceView struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
	Sort   int    `json:"sort"`
}

type resourceRowIn struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Kind   *string `json:"kind"`
	Active *bool   `json:"active"`
	Sort   *int    `json:"sort"`
}

// serveResourceWrite is POST /admin/resources, owner only. Save creates (id 0)
// or updates a room; delete deactivates it. Nothing is deleted: booking items
// and cells point at rooms, and bookings stay as they are.
func serveResourceWrite(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	op, row, bad := readOp[resourceRowIn](r)
	if bad != nil {
		return *bad
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	var err error
	if op == "delete" {
		if row.ID < 1 {
			return failReply(http.StatusNotFound, "not found")
		}
		err = dbJSON(`WITH u AS (UPDATE sbk_resources SET active = false, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM u))`, &out, row.ID)
	} else {
		name := strings.TrimSpace(row.Name)
		var kind, sortOrder, active any
		switch {
		case row.ID < 0:
			return failReply(http.StatusBadRequest, "pick a room")
		case !validName(name, 60):
			return failReply(http.StatusBadRequest, "the name is 1 to 60 characters")
		}
		if row.Kind != nil {
			k := strings.TrimSpace(*row.Kind)
			if len([]rune(k)) > 60 || hasControl(k) {
				return failReply(http.StatusBadRequest, "the kind is up to 60 characters")
			}
			kind = k
		}
		if row.Sort != nil {
			if *row.Sort < 0 || *row.Sort > 100000 {
				return failReply(http.StatusBadRequest, "the order is 0 to 100000")
			}
			sortOrder = *row.Sort
		}
		if row.Active != nil {
			active = *row.Active
		}
		if row.ID == 0 {
			err = dbJSON(`WITH i AS (INSERT INTO sbk_resources (name, kind, active, sort)
    VALUES ($1::text, COALESCE($2::text, ''), COALESCE($3::boolean, true), COALESCE($4::int, 0)) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM i))`, &out, name, kind, active, sortOrder)
		} else {
			err = dbJSON(`WITH u AS (UPDATE sbk_resources SET name = $2::text, kind = COALESCE($3::text, kind),
    active = COALESCE($4::boolean, active), sort = COALESCE($5::int, sort), updated_at = now()
  WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM u))`, &out, row.ID, name, kind, active, sortOrder)
		}
	}
	switch {
	case hostMessageHas(err, "sbk_resources_name_key"):
		return failReply(http.StatusConflict, "that name is in use")
	case err != nil:
		return unavailable()
	case out.ID == nil:
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}
