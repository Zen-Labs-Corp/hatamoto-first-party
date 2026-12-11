package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// The delivery setup screens: zones with their rates and region rules, and the
// collection points. Both are owner only; every value is checked here before
// it reaches a statement, and every statement takes parameters only.

const (
	maxZones         = 10
	maxZoneCountries = 50
	maxZoneName      = 80
	maxRateName      = 60
	maxMoney         = 1_000_000_000
	maxDays          = 60
	maxPosition      = 9999
)

var (
	subdivisionRe = regexp.MustCompile(`^[A-Z]{2}-[A-Z0-9]{1,3}$`)
	postcodeRe    = regexp.MustCompile(`^[A-Z0-9-]{1,10}$`)
	rateKeyRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
)

type zoneIn struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Countries []string   `json:"countries"`
	Rates     []rateRow  `json:"rates"`
	Regions   []regionIn `json:"regions"`
	Position  int        `json:"position"`
	Active    bool       `json:"active"`
	Delete    bool       `json:"delete"`
}

type regionIn struct {
	Kind string `json:"kind"`
	Code string `json:"code"`
	Mode string `json:"mode"`
}

// validateZone checks a zone and tidies it in place: names trimmed, countries
// and region codes upper-cased, new rates keyed "rate-N". It returns every
// problem as a plain sentence, none when the zone is fine.
func validateZone(z *zoneIn) []string {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	z.Name = plainText(z.Name, false)
	if n := utf8.RuneCountInString(z.Name); n < 1 || n > maxZoneName {
		bad("The zone name needs 1 to %d characters.", maxZoneName)
	}
	if z.Position < 0 || z.Position > maxPosition {
		bad("The position must be from 0 to %d.", maxPosition)
	}

	if n := len(z.Countries); n < 1 || n > maxZoneCountries {
		bad("A zone needs 1 to %d countries.", maxZoneCountries)
	}
	seen := map[string]bool{}
	for i, c := range z.Countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		z.Countries[i] = c
		switch {
		case !countryRe.MatchString(c):
			bad("%q is not a two-letter country code.", c)
		case seen[c]:
			bad("%s is listed twice.", c)
		}
		seen[c] = true
	}

	if n := len(z.Rates); n < 1 || n > maxRates {
		bad("A zone needs 1 to %d delivery rates.", maxRates)
	}
	keys := map[string]bool{}
	taken := map[string]bool{} // kept keys, so a new rate never takes one of them
	for _, r := range z.Rates {
		taken[r.Key] = true
	}
	for i := range z.Rates {
		r := &z.Rates[i]
		r.Name = plainText(r.Name, false)
		if n := utf8.RuneCountInString(r.Name); n < 1 || n > maxRateName {
			bad("Rate %d: the name needs 1 to %d characters.", i+1, maxRateName)
		}
		if r.Amount < 0 || r.Amount > maxMoney {
			bad("Rate %d: the price is out of range.", i+1)
		}
		if r.FreeOver < 0 || r.FreeOver > maxMoney {
			bad("Rate %d: the free-delivery threshold is out of range.", i+1)
		}
		r.Kind = strings.TrimSpace(r.Kind)
		switch r.Kind {
		case cartmath.KindFlat:
			r.Kind = ""
			fallthrough
		case "":
			if len(r.Bands) > 0 {
				bad("Rate %d: bands are only for weight or order value.", i+1)
			}
		case cartmath.KindWeight, cartmath.KindValue:
			if msg := cartmath.ValidBands(r.Bands, maxMoney); msg != "" {
				bad("Rate %d: %s", i+1, msg)
			}
		default:
			bad("Rate %d: choose flat, weight or order value.", i+1)
		}
		if len(r.Postcodes) > 0 {
			pcs, msg := cartmath.NormPostcodes(r.Postcodes)
			if msg != "" {
				bad("Rate %d: %s", i+1, msg)
			}
			r.Postcodes = pcs
		}
		if r.MinOrder < 0 || r.MinOrder > maxMoney {
			bad("Rate %d: the minimum order is out of range.", i+1)
		}
		if r.DaysMin < 0 || r.DaysMax > maxDays || r.DaysMin > r.DaysMax {
			bad("Rate %d: delivery days must run from 0 to %d, shortest first.", i+1, maxDays)
		}
		if r.Key == "" {
			n := 1
			for taken["rate-"+strconv.Itoa(n)] {
				n++
			}
			r.Key = "rate-" + strconv.Itoa(n)
			taken[r.Key] = true
		}
		if !rateKeyRe.MatchString(r.Key) || keys[r.Key] {
			bad("Rate %d: its key is not valid or is used twice.", i+1)
		}
		keys[r.Key] = true
	}

	if len(z.Regions) > cartmath.MaxRegions {
		bad("A zone holds at most %d region rules.", cartmath.MaxRegions)
	}
	subdivisions := false
	for i := range z.Regions {
		r := &z.Regions[i]
		r.Code = strings.ToUpper(strings.TrimSpace(r.Code))
		if r.Mode != cartmath.ModeInclude && r.Mode != cartmath.ModeExclude {
			bad("Region rule %d: choose include or exclude.", i+1)
		}
		switch r.Kind {
		case cartmath.KindSubdivision:
			subdivisions = true
			if !subdivisionRe.MatchString(r.Code) {
				bad("Region rule %d: %q is not a state code like US-CA.", i+1, r.Code)
			} else if len(z.Countries) == 1 && r.Code[:2] != z.Countries[0] {
				bad("Region rule %d: %s is not in %s.", i+1, r.Code, z.Countries[0])
			}
		case cartmath.KindPostcode:
			r.Code = strings.ReplaceAll(r.Code, " ", "")
			if !postcodeRe.MatchString(r.Code) {
				bad("Region rule %d: a postcode is 1 to 10 letters, digits or dashes.", i+1)
			}
		default:
			bad("Region rule %d: choose state or postcode.", i+1)
		}
	}
	if subdivisions {
		for _, c := range z.Countries[min(1, len(z.Countries)):] {
			bad("Region rules by state need a zone with one country: move %s to its own zone.", c)
		}
	}
	return errs
}

const (
	sqlAdminZones = `SELECT COALESCE(jsonb_agg(to_jsonb(z) ORDER BY z.position, z.id), '[]'::jsonb) FROM zones z`

	// $1 name, $2 countries, $3 rates, $4 regions, $5 position, $6 active, $7 now, $8 the most zones.
	insertZoneSQL = `WITH ins AS (
  INSERT INTO zones (name, countries, rates, regions, position, active, updated_at)
  SELECT $1, $2::jsonb, $3::jsonb, $4::jsonb, $5::int, $6::boolean, $7::timestamptz
  WHERE (SELECT count(*) FROM zones) < $8::int
  RETURNING id
) SELECT COALESCE((SELECT id FROM ins), 0)`

	// $1 id, then as above.
	updateZoneSQL = `WITH u AS (
  UPDATE zones SET name = $2, countries = $3::jsonb, rates = $4::jsonb, regions = $5::jsonb, position = $6::int,
    active = $7::boolean, updated_at = $8::timestamptz
  WHERE id = $1::bigint RETURNING id
) SELECT count(*) FROM u`

	deleteZoneSQL = `WITH d AS (DELETE FROM zones WHERE id = $1::bigint RETURNING id) SELECT count(*) FROM d`
)

// serveZones answers GET /admin/zones: every zone, the inactive ones too.
func serveZones(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var zones json.RawMessage
	if err := dbJSON(sqlAdminZones, &zones); err != nil {
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true, "zones": zones})
}

// serveZonesPost answers POST /admin/zones: it creates a zone (no id), updates
// one (id) or deletes one (id and delete). Refusals list every problem.
func serveZonesPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var z zoneIn
	if decodeBody(r, &z) != "" || z.ID < 0 || z.ID > maxPathID {
		return failReply(400, "bad request")
	}
	if z.Delete {
		if z.ID == 0 {
			return failReply(400, "bad request")
		}
		n, err := dbCount(deleteZoneSQL, z.ID)
		if err != nil {
			return unavailable()
		}
		if n == 0 {
			return failReply(404, "That zone no longer exists.")
		}
		return jsonReply(200, map[string]any{"ok": true, "id": z.ID})
	}
	if errs := validateZone(&z); len(errs) > 0 {
		return jsonReply(400, map[string]any{"ok": false, "error": errs[0], "errors": errs})
	}
	countries, _ := json.Marshal(z.Countries)
	rates, _ := json.Marshal(z.Rates)
	regions, _ := json.Marshal(nonNilRegions(z.Regions))
	if z.ID == 0 {
		id, err := dbCount(insertZoneSQL, z.Name, string(countries), string(rates), string(regions), z.Position, z.Active, stamp(now()), maxZones)
		if err != nil {
			return unavailable()
		}
		if id == 0 {
			return failReply(409, fmt.Sprintf("At most %d zones", maxZones))
		}
		return jsonReply(200, map[string]any{"ok": true, "id": id})
	}
	n, err := dbCount(updateZoneSQL, z.ID, z.Name, string(countries), string(rates), string(regions), z.Position, z.Active, stamp(now()))
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return failReply(404, "That zone no longer exists.")
	}
	return jsonReply(200, map[string]any{"ok": true, "id": z.ID})
}

func nonNilRegions(rs []regionIn) []regionIn {
	if rs == nil {
		return []regionIn{}
	}
	return rs
}

// dbCount runs a statement that selects one whole number.
func dbCount(sql string, args ...any) (int64, error) {
	var n int64
	err := dbJSON(sql, &n, args...)
	return n, err
}

const (
	maxPickupName         = 80
	maxPickupAddress      = 300
	maxPickupHours        = 200
	maxPickupInstructions = 500
	maxPickupReady        = 120
)

type pickupIn struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	Instructions string `json:"instructions"`
	ReadyText    string `json:"ready_text"`
	Active       bool   `json:"active"`
	Delete       bool   `json:"delete"`
}

// validatePickup checks a collection point and tidies it in place. It returns
// every problem as a plain sentence, none when the place is fine.
func validatePickup(p *pickupIn) []string {
	var errs []string
	p.Name = plainText(p.Name, false)
	p.Address = plainText(p.Address, true)
	p.Hours = plainText(p.Hours, false)
	p.Instructions = plainText(p.Instructions, true)
	p.ReadyText = plainText(p.ReadyText, true)
	if n := utf8.RuneCountInString(p.Name); n < 1 || n > maxPickupName {
		errs = append(errs, fmt.Sprintf("The name needs 1 to %d characters.", maxPickupName))
	}
	for _, f := range []struct {
		label, value string
		max          int
	}{
		{"The address", p.Address, maxPickupAddress}, {"The opening hours", p.Hours, maxPickupHours},
		{"The instructions", p.Instructions, maxPickupInstructions}, {"The ready text", p.ReadyText, maxPickupReady},
	} {
		if utf8.RuneCountInString(f.value) > f.max {
			errs = append(errs, fmt.Sprintf("%s can have at most %d characters.", f.label, f.max))
		}
	}
	return errs
}

const (
	sqlAdminPickups = `SELECT COALESCE(jsonb_agg(to_jsonb(p) - 'updated_at' ORDER BY p.position, p.id), '[]'::jsonb) FROM pickup_locations p`

	// insertPickupSQL takes the lowest free position of 1 to 3, none when all
	// are used. $1 name, $2 address, $3 hours, $4 instructions, $5 ready text,
	// $6 active, $7 now.
	insertPickupSQL = `WITH ins AS (
  INSERT INTO pickup_locations (name, address, hours, instructions, ready_text, position, active, updated_at)
  SELECT $1, $2, $3, $4, $5, p, $6::boolean, $7::timestamptz FROM generate_series(1, 3) AS p
  WHERE p NOT IN (SELECT position FROM pickup_locations) ORDER BY p LIMIT 1
  ON CONFLICT (position) DO NOTHING RETURNING id
) SELECT COALESCE((SELECT id FROM ins), 0)`

	// The position stays. $1 id, then as above.
	updatePickupSQL = `WITH u AS (
  UPDATE pickup_locations SET name = $2, address = $3, hours = $4, instructions = $5, ready_text = $6,
    active = $7::boolean, updated_at = $8::timestamptz
  WHERE id = $1::bigint RETURNING id
) SELECT count(*) FROM u`

	deletePickupSQL = `WITH d AS (DELETE FROM pickup_locations WHERE id = $1::bigint RETURNING id) SELECT count(*) FROM d`
)

// servePickups answers GET /admin/pickups: every collection point, the
// inactive ones too.
func servePickups(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var places json.RawMessage
	if err := dbJSON(sqlAdminPickups, &places); err != nil {
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true, "pickups": places})
}

// servePickupsPost answers POST /admin/pickups: it creates a place (no id), updates
// one (id) or deletes one (id and delete). The position is never the client's:
// a new place takes the lowest free one, an update keeps its own.
func servePickupsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var p pickupIn
	if decodeBody(r, &p) != "" || p.ID < 0 || p.ID > maxPathID {
		return failReply(400, "bad request")
	}
	if p.Delete {
		if p.ID == 0 {
			return failReply(400, "bad request")
		}
		n, err := dbCount(deletePickupSQL, p.ID)
		if err != nil {
			return unavailable()
		}
		if n == 0 {
			return failReply(404, "That pickup place no longer exists.")
		}
		return jsonReply(200, map[string]any{"ok": true, "id": p.ID})
	}
	if errs := validatePickup(&p); len(errs) > 0 {
		return jsonReply(400, map[string]any{"ok": false, "error": errs[0], "errors": errs})
	}
	if p.ID == 0 {
		id, err := dbCount(insertPickupSQL, p.Name, p.Address, p.Hours, p.Instructions, p.ReadyText, p.Active, stamp(now()))
		if err != nil {
			return unavailable()
		}
		if id == 0 {
			return failReply(409, fmt.Sprintf("At most %d pickup places", maxPickups))
		}
		return jsonReply(200, map[string]any{"ok": true, "id": id})
	}
	n, err := dbCount(updatePickupSQL, p.ID, p.Name, p.Address, p.Hours, p.Instructions, p.ReadyText, p.Active, stamp(now()))
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return failReply(404, "That pickup place no longer exists.")
	}
	return jsonReply(200, map[string]any{"ok": true, "id": p.ID})
}
