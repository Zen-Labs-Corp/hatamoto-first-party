package main

import (
	"net/http"
	"slices"

	"hatamoto.dev/sdk"
)

// Booking rules are kept per session type: the id of the class entry. A class
// without a row is open to everyone and includes nothing.

func init() {
	adminRoute("GET /admin/class-rules", serveClassRules)
	adminRoute("POST /admin/class-rules", serveClassRuleSave)
}

const (
	maxClassTiers   = 32
	maxClassIDBytes = 64
	maxRuleAge      = 120
	ageMessage      = "an age is a whole number from 0 to 120, the lowest first"
)

// classRule is one session type's rule.
type classRule struct {
	ClassID       string   `json:"class_id"`
	Booking       string   `json:"booking"` // open | none
	Who           string   `json:"who"`     // everyone | members | tiers
	Tiers         []string `json:"tiers"`
	IncludedTiers []string `json:"included_tiers"`
	MinAge        *int     `json:"min_age"` // whole years on the session day; nil = no bound
	MaxAge        *int     `json:"max_age"`
}

const classRulesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('class_id', class_id, 'booking', booking, 'who', who, 'tiers', to_jsonb(tiers), 'included_tiers', to_jsonb(included_tiers), 'min_age', min_age, 'max_age', max_age) ORDER BY class_id), '[]'::jsonb)
FROM (SELECT * FROM cb_class_rules ORDER BY class_id LIMIT 500) r`

// serveClassRules is GET /admin/class-rules: the stored rules and the class
// entries they can be set for. A class list that cannot be read comes back
// empty with classes_unavailable.
func serveClassRules(sdk.HTTPRequest) sdk.HTTPResponse {
	var rules []classRule
	if err := dbJSON(classRulesSQL, &rules); err != nil {
		logStep("class rules", err)
		return unavailable()
	}
	if rules == nil {
		rules = []classRule{}
	}
	reply := map[string]any{"ok": true, "rules": rules}
	classes, err := listEntries(classSchema)
	if err != nil {
		logStep("class rules classes", err)
		classes = []entry{}
		reply["classes_unavailable"] = true
	}
	reply["classes"] = classes
	return jsonReply(http.StatusOK, reply)
}

// clean checks a rule and puts its tier lists in order without repeats. It
// returns a message for the owner when the rule is not valid.
func (c *classRule) clean() string {
	switch {
	case len(c.ClassID) < 1 || len(c.ClassID) > maxClassIDBytes || !validText(c.ClassID, maxClassIDBytes):
		return "the class is not valid"
	case c.Booking != "open" && c.Booking != "none":
		return "booking is open or none"
	case c.Who != "everyone" && c.Who != "members" && c.Who != "tiers":
		return "who may book is everyone, members or tiers"
	}
	var ok bool
	if c.Tiers, ok = cleanTiers(c.Tiers); !ok {
		return "a tier is a lower-case slug, at most 32 of them"
	}
	if c.IncludedTiers, ok = cleanTiers(c.IncludedTiers); !ok {
		return "a tier is a lower-case slug, at most 32 of them"
	}
	if c.Who == "tiers" && len(c.Tiers) == 0 {
		return "name at least one tier"
	}
	if c.Who != "tiers" {
		c.Tiers = []string{}
	}
	for _, a := range []*int{c.MinAge, c.MaxAge} {
		if a != nil && (*a < 0 || *a > maxRuleAge) {
			return ageMessage
		}
	}
	if c.MinAge != nil && c.MaxAge != nil && *c.MinAge > *c.MaxAge {
		return ageMessage
	}
	return ""
}

// cleanTiers sorts a tier list and drops repeats; it reports false for a
// slug the core would not issue or for too many.
func cleanTiers(in []string) ([]string, bool) {
	out := []string{}
	for _, t := range in {
		if !tierSlugRe.MatchString(t) {
			return nil, false
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out, len(out) <= maxClassTiers
}

// isDefault reports a rule that says what no row says.
func (c classRule) isDefault() bool {
	return c.Booking == "open" && c.Who == "everyone" && len(c.IncludedTiers) == 0 && c.MinAge == nil && c.MaxAge == nil
}

const classRuleSaveSQL = `INSERT INTO cb_class_rules (class_id, booking, who, tiers, included_tiers, min_age, max_age, updated_at)
VALUES ($1, $2, $3, ARRAY(SELECT jsonb_array_elements_text($4::jsonb)), ARRAY(SELECT jsonb_array_elements_text($5::jsonb)), $6::smallint, $7::smallint, now())
ON CONFLICT (class_id) DO UPDATE SET booking = $2, who = $3, tiers = EXCLUDED.tiers, included_tiers = EXCLUDED.included_tiers, min_age = $6::smallint, max_age = $7::smallint, updated_at = now()`

// The tier lists travel as JSON arrays, which the host sends as JSON text.

// serveClassRuleSave is POST /admin/class-rules: one rule per class entry. A
// rule that equals the default is removed.
func serveClassRuleSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in classRule
	if !decodeBody(r, &in) {
		return badRequest()
	}
	if msg := in.clean(); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var err error
	if in.isDefault() {
		err = dbExec(`DELETE FROM cb_class_rules WHERE class_id = $1`, in.ClassID)
	} else {
		err = dbExec(classRuleSaveSQL, in.ClassID, in.Booking, in.Who, in.Tiers, in.IncludedTiers, in.MinAge, in.MaxAge)
	}
	if err != nil {
		return writeError(err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "rule": in})
}
