package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// meCatalogueSQL is the room types with their units and the active rate plans:
// names and ids only, for the admin page's pickers.
const meCatalogueSQL = `SELECT jsonb_build_object(
  'room_types', (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', rt.id, 'name', rt.name, 'active', rt.active, 'kind', rt.stay_kind,
      'units', (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', u.id, 'label', u.label, 'active', u.active) ORDER BY u.label), '[]'::jsonb)
                FROM stay_units u WHERE u.room_type_id = rt.id)) ORDER BY rt.name, rt.id), '[]'::jsonb)
    FROM (SELECT * FROM stay_room_types ORDER BY name, id LIMIT 100) rt),
  'rate_plans', (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', p.id, 'code', p.code, 'name', p.name,
      'payment_mode', p.payment_mode, 'active', p.active) ORDER BY p.id), '[]'::jsonb)
    FROM (SELECT * FROM stay_rate_plans ORDER BY id LIMIT 100) p))`

type meUnit struct {
	ID     int64  `json:"id"`
	Label  string `json:"label"`
	Active bool   `json:"active"`
}

type meRoomType struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Active bool     `json:"active"`
	Kind   string   `json:"kind"` // stay_kind: room or entire_place
	Units  []meUnit `json:"units"`
}

type mePlan struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	PaymentMode string `json:"payment_mode"`
	Active      bool   `json:"active"`
}

// serveMe is GET /admin/me for owner and editor: who is asking, the hotel's
// currency, date and zone, and the catalogue the forms pick from.
func serveMe(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	s, _ := readFlowSettings()
	var cat struct {
		RoomTypes []meRoomType `json:"room_types"`
		RatePlans []mePlan     `json:"rate_plans"`
	}
	if err := dbJSON(meCatalogueSQL, &cat); err != nil {
		return unavailable()
	}
	if cat.RoomTypes == nil {
		cat.RoomTypes = []meRoomType{}
	}
	if cat.RatePlans == nil {
		cat.RatePlans = []mePlan{}
	}
	for i := range cat.RoomTypes {
		if cat.RoomTypes[i].Units == nil {
			cat.RoomTypes[i].Units = []meUnit{}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "role": u.Role, "currency": s.Base.Currency,
		"today": hotelToday(s.Loc), "timezone": s.Loc.String(),
		"catalogue": cat,
	})
}
