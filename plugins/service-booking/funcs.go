package main

import (
	"encoding/json"
	"strings"

	"hatamoto.dev/sdk/guest"
)

// The template funcs of the contract (sections 1 and 22). Each makes at most
// one db.query (price_line adds one settings.get) and renders nothing, never
// an error, on a bad argument, a host error or a panic: a func that fails
// three times is paused.
const (
	funcPriceLine = "price_line"
	funcBookable  = "bookable"
	funcStaffLine = "staff_line"
)

func init() {
	guest.OnFunc(funcPriceLine, safe(priceLine))
	guest.OnFunc(funcBookable, safe(bookable))
	guest.OnFunc(funcStaffLine, safe(staffLine))
}

// safe turns a func body into a registered func that never fails.
func safe(fn func([]json.RawMessage) string) func([]json.RawMessage) (string, error) {
	return func(args []json.RawMessage) (out string, err error) {
		defer func() {
			if recover() != nil {
				out, err = "", nil
			}
		}()
		return fn(args), nil
	}
}

// idArg reads the service id, the first of at most max arguments.
func idArg(args []json.RawMessage, max int) (string, bool) {
	if len(args) < 1 || len(args) > max {
		return "", false
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !serviceIDPattern.MatchString(id) {
		return "", false
	}
	return id, true
}

// priceLine is `price_line <service id> [price_to]`: the price text of
// loadPriceFacts and priceText. price_to (whole units) is passed by the
// plugin's own sections from the entry.
func priceLine(args []json.RawMessage) string {
	id, ok := idArg(args, 2)
	if !ok {
		return ""
	}
	f, ok, err := loadPriceFacts(id)
	if err != nil || !ok || !f.Active {
		return ""
	}
	var to int64
	var hasTo bool
	if len(args) == 2 {
		to, hasTo = priceToArg(args[1])
	}
	return priceText(f, to, hasTo, loadSettings().Currency)
}

// bookable is `bookable <service id>`: "1" when the service row exists, is
// active and is bookable online.
func bookable(args []json.RawMessage) string {
	id, ok := idArg(args, 1)
	if !ok {
		return ""
	}
	f, ok, err := loadPriceFacts(id)
	if err != nil || !ok || !f.Active || !f.Bookable {
		return ""
	}
	return "1"
}

const staffLineSQL = `SELECT coalesce(jsonb_agg(jsonb_build_object('name', st.name, 'role', st.role) ORDER BY st.sort, st.name, st.id), '[]'::jsonb)
FROM sbk_staff_services ss JOIN sbk_staff st ON st.id = ss.staff_id
WHERE ss.service_id = $1 AND st.active AND st.bookable`

const staffLineMax = 3

// staffLine is `staff_line <service id>`: the distinct roles of the active,
// bookable people who do the service ("Stylist or Senior stylist"), their
// names when nobody has a role, "" when nobody does it.
func staffLine(args []json.RawMessage) string {
	id, ok := idArg(args, 1)
	if !ok {
		return ""
	}
	var staff []struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if dbJSON(staffLineSQL, &staff, id) != nil {
		return ""
	}
	var roles, names []string
	seen := map[string]bool{}
	for _, s := range staff {
		if role := strings.TrimSpace(s.Role); role != "" && !seen[role] {
			seen[role] = true
			roles = append(roles, role)
		}
		if name := strings.TrimSpace(s.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(roles) == 0 {
		roles = names
	}
	return joinOr(roles[:min(len(roles), staffLineMax)])
}

// joinOr writes "a", "a or b" or "a, b or c".
func joinOr(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " or " + xs[len(xs)-1]
}
