package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"slices"

	"hatamoto.dev/sdk/guest"
)

const maxGeoIDBytes = 64

func init() { guest.OnFunc("geo", geoFunc) }

// geoQuery returns the point of one published entry: the manual pair when both
// coordinates are set, else the cached geocode pair.
const geoQuery = `SELECT jsonb_build_object(
  'lat', CASE WHEN e.latitude IS NOT NULL AND e.longitude IS NOT NULL THEN e.latitude ELSE g.latitude END,
  'lng', CASE WHEN e.latitude IS NOT NULL AND e.longitude IS NOT NULL THEN e.longitude ELSE g.longitude END,
  'p', e.location_precision, 's', e.status)
FROM lst_entries e LEFT JOIN lst_geocode g ON e.address_hash <> '' AND g.address_hash = e.address_hash
WHERE e.entity_id = $1 AND e.published`

// geoFunc is the template func geo: "lat,lng,radius" for the entry whose id is
// the argument, "" when it has no point, is hidden or anything fails. The
// point is always the public one (publicPoint). It never returns an error: a
// failing func is paused by the host.
func geoFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 1 {
		return "", nil
	}
	var id string
	if err := json.Unmarshal(args[0], &id); err != nil || id == "" || len(id) > maxGeoIDBytes {
		return "", nil
	}
	s := loadSettings()
	var row struct {
		Lat    *float64 `json:"lat"`
		Lng    *float64 `json:"lng"`
		Prec   string   `json:"p"`
		Status string   `json:"s"`
	}
	if dbJSON(geoQuery, &row, id) != nil || row.Lat == nil || row.Lng == nil || slices.Contains(s.HiddenStatuses, row.Status) {
		return "", nil
	}
	lat, lng, r := publicPoint(id, *row.Lat, *row.Lng, row.Prec, s.AreaRadiusM)
	return formatGeo(lat, lng, r), nil
}
