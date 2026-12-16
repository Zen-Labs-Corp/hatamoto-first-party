package main

import (
	"encoding/json"
	"net/http"
	"regexp"

	"hatamoto.dev/sdk"
)

// geocodeIDRe is an entity id, or "all", in the path of a retry.
var geocodeIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// maxQueueAll caps one "queue all" request.
const (
	maxQueueAll     = 500
	maxQueueAllText = "500"
)

// notManualSQL keeps the queue rows of entries without a manual lat/lng pair
// (and the office row); a pair is never geocoded, so a stale row is not shown
// as queued. It reads the queue row as the outer query (the column is unambiguous: entries have no subject).
const notManualSQL = `NOT EXISTS (SELECT 1 FROM lst_entries m WHERE m.entity_id = subject AND m.latitude IS NOT NULL AND m.longitude IS NOT NULL)`

// geocodeStateSQL answers one jsonb document: the queue counts and up to 50
// rows (queued, waiting for a retry, or cached as a miss). Coordinates and
// addresses are not selected.
const geocodeStateSQL = `SELECT jsonb_build_object(
 'queued', (SELECT count(*) FROM lst_geocode_queue WHERE subject <> 'office' AND next_at <= now() AND ` + notManualSQL + `),
 'waiting', (SELECT count(*) FROM lst_geocode_queue WHERE subject <> 'office' AND next_at > now() AND ` + notManualSQL + `),
 'missed', (SELECT count(*) FROM lst_entries e JOIN lst_geocode g ON g.address_hash = e.address_hash AND g.latitude IS NULL
            WHERE e.address_hash <> '' AND (e.latitude IS NULL OR e.longitude IS NULL)),
 'office_queued', EXISTS (SELECT 1 FROM lst_geocode_queue WHERE subject = 'office'),
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('entity_id', y.entity_id, 'name', y.name, 'state', y.state,
      'attempts', y.attempts, 'next_at', y.next_at) ORDER BY y.rank, y.next_at, y.entity_id)
   FROM (SELECT * FROM (
      SELECT q.subject AS entity_id, COALESCE(e.name, '') AS name, CASE WHEN q.next_at <= now() THEN 'queued' ELSE 'waiting' END AS state,
             q.attempts, q.next_at, CASE WHEN q.next_at <= now() THEN 1 ELSE 2 END AS rank
      FROM lst_geocode_queue q LEFT JOIN lst_entries e ON e.entity_id = q.subject WHERE q.subject <> 'office' AND ` + notManualSQL + `
      UNION ALL
      SELECT e.entity_id, e.name, 'missed', 0, NULL::timestamptz, 3
      FROM lst_entries e JOIN lst_geocode g ON g.address_hash = e.address_hash AND g.latitude IS NULL
      WHERE e.address_hash <> '' AND (e.latitude IS NULL OR e.longitude IS NULL)
        AND NOT EXISTS (SELECT 1 FROM lst_geocode_queue q WHERE q.subject = e.entity_id)
     ) u ORDER BY rank, next_at, entity_id LIMIT 50) y), '[]'::jsonb))`

type geocodeRow struct {
	EntityID string  `json:"entity_id"`
	Name     string  `json:"name"`
	State    string  `json:"state"`
	Attempts int     `json:"attempts"`
	NextAt   *string `json:"next_at"`
}

// serveGeocode is GET /admin/geocode: what the geocoder is set to and what is
// waiting. It never returns the key, an address or a coordinate.
func serveGeocode(sdk.HTTPRequest) sdk.HTTPResponse {
	var st struct {
		Queued       int64        `json:"queued"`
		Waiting      int64        `json:"waiting"`
		Missed       int64        `json:"missed"`
		OfficeQueued bool         `json:"office_queued"`
		Rows         []geocodeRow `json:"rows"`
	}
	if err := dbJSON(geocodeStateSQL, &st); err != nil {
		return unavailable()
	}
	s := loadSettings()
	host := s.SiteHost
	if host == "" {
		_, _ = kvGet("ua_host", &host)
	}
	if st.Rows == nil {
		st.Rows = []geocodeRow{}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"geocoder": s.Geocoder, "key_set": s.GeocoderKey != "", "ua_host": host,
		"queued": st.Queued, "waiting": st.Waiting, "missed": st.Missed,
		"office": officeState(s, st.OfficeQueued), "rows": st.Rows,
	})
}

// officeState is none (no office address), queued, ok or missed.
func officeState(s settings, queued bool) string {
	if normAddress(s.OfficeAddress) == "" {
		return "none"
	}
	if queued {
		return "queued"
	}
	var p map[string]float64
	if found, err := kvGet(keyOfficePoint, &p); err == nil && found {
		return "ok"
	}
	var h string
	if found, err := kvGet(keyOfficeHash, &h); err == nil && found {
		return "missed"
	}
	return "queued"
}

// serveGeocodeQueue is POST /admin/geocode/{id}: queue one entry (dropping its
// cached miss) or, for "all", every indexed entry without a point. It only
// queues; the cron fetches.
func serveGeocodeQueue(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !staff(r.User) {
		return forbidden()
	}
	id := r.PathValues["id"]
	if !geocodeIDRe.MatchString(id) {
		return plain(http.StatusNotFound, "not found")
	}
	if r.Body != "" || r.BodyB64 != "" {
		return failReply(http.StatusBadRequest, "bad request")
	}
	s := loadSettings()
	if s.Geocoder == "off" {
		return failReply(http.StatusConflict, "the geocoder is off")
	}
	if id == "all" {
		return queueAll(s)
	}
	return queueOne(id, s)
}

func queueOne(id string, s settings) sdk.HTTPResponse {
	var e entityDTO
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		if isNotFound(err) {
			return plain(http.StatusNotFound, "not found")
		}
		return unavailable()
	}
	if e.Status != "published" || !s.accepts(e.SchemaSlug) {
		return plain(http.StatusNotFound, "not found")
	}
	if e.ID == "" {
		e.ID = id
	}
	addr := entryAddress(e.Attributes, s)
	manual := coord(e.Attributes[s.attr("latitude_attr")], 90) != nil && coord(e.Attributes[s.attr("longitude_attr")], 180) != nil
	if addr == "" || manual {
		return jsonReply(http.StatusAccepted, map[string]any{"queued": 0})
	}
	if dbExec(`DELETE FROM lst_geocode WHERE address_hash = $1 AND latitude IS NULL`, addressHash(addr)) != nil {
		return unavailable()
	}
	enqueueGeocode(e, s)
	return jsonReply(http.StatusAccepted, map[string]any{"queued": 1})
}

const queueAllSelectSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.entity_id, 'hash', x.address_hash,
   'line', x.facets ->> $1::text, 'town', x.facets ->> $2::text, 'postcode', x.facets ->> $3::text)), '[]'::jsonb)
FROM (SELECT entity_id, address_hash, facets FROM lst_entries
      WHERE published AND address_hash <> '' AND (latitude IS NULL OR longitude IS NULL)
        AND NOT EXISTS (SELECT 1 FROM lst_geocode g WHERE g.address_hash = lst_entries.address_hash AND g.latitude IS NOT NULL)
      ORDER BY entity_id LIMIT ` + maxQueueAllText + `) x`

const queueAllInsertSQL = `INSERT INTO lst_geocode_queue (subject, address_hash, address, ua_host, attempts, next_at, queued_at)
SELECT x.subject, x.address_hash, x.address, $2::text, 0, now(), now() FROM jsonb_to_recordset($1::jsonb) AS x(subject text, address_hash text, address text)
ON CONFLICT (subject) DO UPDATE SET address_hash = EXCLUDED.address_hash, address = EXCLUDED.address, ua_host = EXCLUDED.ua_host, attempts = 0, next_at = now()`

func queueAll(s settings) sdk.HTTPResponse {
	var found []struct {
		ID       string `json:"id"`
		Hash     string `json:"hash"`
		Line     string `json:"line"`
		Town     string `json:"town"`
		Postcode string `json:"postcode"`
	}
	if dbJSON(queueAllSelectSQL, &found, s.attr("address_line_attr"), s.attr("town_attr"), s.attr("postcode_attr")) != nil {
		return unavailable()
	}
	type item struct {
		Subject string `json:"subject"`
		Hash    string `json:"address_hash"`
		Address string `json:"address"`
	}
	items := make([]item, 0, len(found))
	hashes := make([]string, 0, len(found))
	for _, f := range found {
		addr := normAddress(f.Line, f.Town, f.Postcode)
		// A facet that was too big to keep gives a partial address; the
		// stored hash would no longer match it.
		if addr == "" || addressHash(addr) != f.Hash {
			continue
		}
		items = append(items, item{f.ID, f.Hash, addr})
		hashes = append(hashes, f.Hash)
	}
	if len(items) == 0 {
		return jsonReply(http.StatusAccepted, map[string]any{"queued": 0})
	}
	raw, _ := json.Marshal(items)
	hs, _ := json.Marshal(hashes)
	host := s.SiteHost
	if host == "" {
		_, _ = kvGet("ua_host", &host)
	}
	if dbExec(`DELETE FROM lst_geocode WHERE latitude IS NULL AND address_hash IN (SELECT jsonb_array_elements_text($1::jsonb))`, string(hs)) != nil ||
		dbExec(queueAllInsertSQL, string(raw), host) != nil {
		return unavailable()
	}
	return jsonReply(http.StatusAccepted, map[string]any{"queued": len(items)})
}
