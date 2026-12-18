package main

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	digestHour = 8 // site time at which daily and weekly digests start
	// backStatus is the status a back-on-market entry came from, besides the
	// archived statuses.
	backStatus = "under_offer"
)

var zoneRe = regexp.MustCompile(`^[A-Za-z0-9_+/-]{1,64}$`)

// siteZone is the site's time zone name, UTC when the host does not say.
func siteZone() string {
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err != nil || !zoneRe.MatchString(info.TimeZone) {
		return "UTC"
	}
	return info.TimeZone
}

// dueCond selects the active alerts to mail now. $1 is the time of the run and
// $2 the site time zone. Instant alerts run every time; a daily alert runs at
// the first run from 08:00 site time on a day it has not been checked on; a
// weekly one does the same on Mondays.
const dueCond = `status = 'active' AND (frequency = 'instant' OR (frequency IN ('daily', 'weekly')
 AND ($1::timestamptz AT TIME ZONE $2::text)::time >= '08:00'
 AND (frequency = 'daily' OR extract(isodow FROM ($1::timestamptz AT TIME ZONE $2::text)) = 1)
 AND (checked_at IS NULL OR (checked_at AT TIME ZONE $2::text)::date < ($1::timestamptz AT TIME ZONE $2::text)::date)))`

// listDue reads the alerts due now, the longest unchecked first. An unusable
// zone name falls back to UTC.
func listDue(n int) ([]alertRow, error) {
	zone := siteZone()
	rows, err := listAlerts(dueCond, `checked_at NULLS FIRST, id`, n, stamp(now()), zone)
	if err != nil && zone != "UTC" {
		rows, err = listAlerts(dueCond, `checked_at NULLS FIRST, id`, n, stamp(now()), "UTC")
	}
	return rows, err
}

// digestRow is one entry that triggered an alert. Kind is new, drop or back.
type digestRow struct {
	searchRow
	Kind string `json:"kind"`
}

type digestResult struct {
	Now   string      `json:"now"` // database time of the query
	Total int         `json:"total"`
	Rows  []digestRow `json:"rows"`
}

// digestSQL finds what changed for one alert since its last check, within the
// search's own conditions (which leave out hidden and archived statuses):
//   - new: listed after the check and not mailed to this alert before;
//   - drop: the price fell after the check;
//   - back: the status changed after the check from an archived or under-offer
//     status to one that is neither.
//
// It answers the count of all and the first maxDigestCards, newest first.
func digestSQL(a alertRow, s settings) (string, []any) {
	spec, q := a.Filters.spec()
	b := buildSearch(spec, q, s, false)
	var args argList
	w := where(&args, b.Base, b.User)
	col := [2]string{args.add(b.cols[0]), args.add(b.cols[1])} // address and town
	checked := a.CheckedAt
	if checked == "" {
		checked = stamp(now()) // never confirmed: nothing is new yet
	}
	c := args.add(checked) + "::timestamptz"
	id := args.add(a.ID) + "::bigint"
	back := args.add(jsonText(append(append([]string{}, s.ArchivedStatuses...), backStatus))) + "::jsonb"
	sql := `WITH hits AS (SELECT x.*, CASE
 WHEN x.listed_at > ` + c + ` AND NOT EXISTS (SELECT 1 FROM lst_alert_sends m WHERE m.alert_id = ` + id + ` AND m.entity_id = x.entity_id) THEN 'new'
 WHEN x.price_changed_at > ` + c + ` AND x.price_minor < x.previous_price_minor THEN 'drop'
 WHEN x.status_changed_at > ` + c + ` AND ` + back + ` @> to_jsonb(x.previous_status) AND NOT (` + back + ` @> to_jsonb(x.status)) THEN 'back'
 END AS kind FROM lst_entries x WHERE ` + w + `)
SELECT jsonb_build_object('now', now(), 'total', (SELECT count(*) FROM hits WHERE kind IS NOT NULL),
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', h.entity_id, 'name', h.name, 'status', h.status,
    'price_minor', h.price_minor, 'previous_price_minor', h.previous_price_minor, 'currency', h.currency,
    'path', h.path, 'photo', h.photo, 'kind', h.kind,
    'address', h.facets -> ` + col[0] + `::text, 'town', h.facets -> ` + col[1] + `::text, 'card', h.ld -> 'card', 'precision', h.location_precision) ORDER BY h.listed_at DESC, h.entity_id)
  FROM (SELECT * FROM hits WHERE kind IS NOT NULL ORDER BY listed_at DESC, entity_id LIMIT ` + strconv.Itoa(maxDigestCards) + `) h), '[]'::jsonb))`
	return sql, args.args
}

// digests mails each due alert its changes, within the run's budget and time.
// An alert with nothing to report only moves its check time on. A refusal by
// the mailer leaves the alert as it is for the next run.
func (r *alertRun) digests() {
	if !r.canSend() {
		return
	}
	rows, err := listDue(r.budget)
	if err != nil {
		logLine("listings: due alerts not read")
		return
	}
	for _, a := range rows {
		if r.stopped || !now().Before(r.deadline) {
			return
		}
		sql, args := digestSQL(a, r.s)
		var res digestResult
		if err := dbJSON(sql, &res, args...); err != nil {
			logLine("listings: alert digest not read")
			continue
		}
		if len(res.Rows) == 0 {
			advanceChecked(a.ID, res.Now, false)
			continue
		}
		if r.budget <= 0 {
			return
		}
		items := make([]alertItem, len(res.Rows))
		ids := make([]string, len(res.Rows))
		for i, row := range res.Rows {
			items[i] = alertItem{Card: digestCard(r.s, r.origin, row.searchRow), Kind: row.Kind}
			ids[i] = row.ID
		}
		if !r.send(digestMail(r.origin, r.ref(a), items, res.Total-len(items)), "alert digest") {
			continue
		}
		advanceChecked(a.ID, res.Now, true)
		idList, _ := json.Marshal(ids)
		if err := dbExec(`INSERT INTO lst_alert_sends (alert_id, entity_id, sent_at)
 SELECT $1::bigint, v, $3::timestamptz FROM jsonb_array_elements_text($2::jsonb) v
 ON CONFLICT (alert_id, entity_id) DO UPDATE SET sent_at = EXCLUDED.sent_at`, a.ID, string(idList), stamp(now())); err != nil {
			logLine("listings: alert sends not stored")
		}
	}
}

// advanceChecked moves the alert's check time to the database time of the
// query that found its changes; sent also records the mail.
func advanceChecked(id int64, dbNow string, sent bool) {
	sql := `UPDATE lst_alerts SET checked_at = $2::timestamptz WHERE id = $1`
	args := []any{id, dbNow}
	if sent {
		sql = `UPDATE lst_alerts SET checked_at = $2::timestamptz, last_sent_at = $3::timestamptz WHERE id = $1`
		args = append(args, stamp(now()))
	}
	if err := dbExec(sql, args...); err != nil {
		logLine("listings: alert check time not stored")
	}
}

// digestCard is the mail card of an entry row.
func digestCard(s settings, origin string, r searchRow) card {
	c := card{Name: capRunes(plainText(r.Name, false), maxFieldText)}
	if c.Name == "" {
		c.Name = fallbackTitle
	}
	if r.PriceMinor != nil {
		cur := r.Currency
		if cur == "" {
			cur = s.Currency
		}
		c.Price = formatPrice(*r.PriceMinor, cur)
		if r.Card != nil {
			if w, ok := periodWords[r.Card.Period]; ok {
				c.Price += " " + w
			}
		}
	}
	var place []string
	for _, v := range []any{r.street(), r.Town} {
		if p := plainText(attrText(v), false); p != "" {
			place = append(place, p)
		}
	}
	if r.Card != nil {
		c.Company = capRunes(plainText(r.Card.Company, false), maxFieldText)
		if len(place) == 0 && r.Card.Place != "" {
			place = append(place, plainText(r.Card.Place, false))
		}
	}
	c.Address = strings.Join(place, ", ")
	if p := sitePath(r.Path); p != "" {
		c.Link = origin + p
	}
	c.Photo = photoURL(r.Photo, c.Link)
	return c
}
