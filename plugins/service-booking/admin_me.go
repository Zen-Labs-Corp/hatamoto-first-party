package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

const adminMeSQL = `SELECT jsonb_build_object(
 'staff', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name) ORDER BY sort, name, id)
   FROM (SELECT * FROM sbk_staff WHERE active AND bookable ORDER BY sort, name, id LIMIT 100) s), '[]'::jsonb),
 'resources', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name) ORDER BY sort, name, id)
   FROM (SELECT * FROM sbk_resources WHERE active ORDER BY sort, name, id LIMIT 100) r), '[]'::jsonb),
 'services', COALESCE((SELECT jsonb_agg(jsonb_build_object('service_id', v.service_id, 'name', v.name,
     'duration_minutes', v.duration_minutes, 'buffer_after_minutes', v.buffer_after_minutes,
     'staff_ids', COALESCE((SELECT jsonb_agg(ss.staff_id ORDER BY ss.staff_id) FROM sbk_staff_services ss WHERE ss.service_id = v.service_id), '[]'::jsonb),
     'resource_ids', COALESCE((SELECT jsonb_agg(sr.resource_id ORDER BY sr.resource_id) FROM sbk_service_resources sr WHERE sr.service_id = v.service_id), '[]'::jsonb))
     ORDER BY v.sort, v.name, v.service_id)
   FROM (SELECT * FROM sbk_services WHERE active ORDER BY sort, name, service_id LIMIT 200) v), '[]'::jsonb))`

type meNamed struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type meService struct {
	ServiceID   string  `json:"service_id"`
	Name        string  `json:"name"`
	Duration    int     `json:"duration_minutes"`
	Buffer      int     `json:"buffer_after_minutes"`
	StaffIDs    []int64 `json:"staff_ids"`
	ResourceIDs []int64 `json:"resource_ids"`
}

// serveMe is GET /admin/me for owner and editor: the role, the time zone and
// the lists the booking and block forms pick from. Payment rules and price
// overrides stay in GET /admin/services. A settings error is a 503: the
// admin page then retries instead of keeping a default currency exponent.
func serveMe(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	syncEntriesIfDue()
	var res struct {
		Staff     []meNamed   `json:"staff"`
		Resources []meNamed   `json:"resources"`
		Services  []meService `json:"services"`
	}
	if err := dbJSON(adminMeSQL, &res); err != nil {
		return unavailable()
	}
	if res.Staff == nil {
		res.Staff = []meNamed{}
	}
	if res.Resources == nil {
		res.Resources = []meNamed{}
	}
	if res.Services == nil {
		res.Services = []meService{}
	}
	for i := range res.Services {
		if res.Services[i].StaffIDs == nil {
			res.Services[i].StaffIDs = []int64{}
		}
		if res.Services[i].ResourceIDs == nil {
			res.Services[i].ResourceIDs = []int64{}
		}
	}
	// The forms scale every amount by currency_exp, so a settings error
	// refuses the request instead of reporting a default currency.
	set, err := loadSettingsStrict()
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "role": u.Role, "timezone": set.Timezone, "currency": set.Currency, "currency_exp": currencyExp(set.Currency),
		"today": now().In(set.Loc).Format(dateLayout), "staff": res.Staff, "resources": res.Resources, "services": res.Services})
}
