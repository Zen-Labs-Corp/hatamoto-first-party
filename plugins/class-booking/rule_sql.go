package main

// The booking rules of a session type (cb_class_rules) are applied inside the
// booking statements, from two values the server read from the access
// provider: the visitor's level and tiers. A form never carries either.

// ruleCTE is the CTE "cr": the rule of the class of the session session names
// (an SQL expression), no row when the class has no rule.
func ruleCTE(session string) string {
	return `cr AS (SELECT r.* FROM cb_class_rules r JOIN cb_sessions rs ON rs.class_id = r.class_id WHERE rs.id = ` + session + `)`
}

// tiersArray turns the visitor's tiers, sent as a JSON array in the
// parameter, into a text array.
func tiersArray(param string) string {
	return `ARRAY(SELECT jsonb_array_elements_text(` + param + `::jsonb))`
}

// ruleNone is true for a session type that cannot be booked online.
const ruleNone = `(SELECT booking FROM cr) = 'none'`

// ruleMembersOnly is true when the who rule keeps the visitor out: members
// only and a visitor who is not a member (the word public is refused in SQL), or chosen tiers and none of them held.
func ruleMembersOnly(level, tiers string) string {
	return `((SELECT who FROM cr) = 'members' AND ` + level + ` NOT IN ('members', 'paid') OR (SELECT who FROM cr) = 'tiers' AND NOT ((SELECT tiers FROM cr) && ` + tiers + `))`
}

// includedMaxPlaces is the most places an included booking holds. The access
// provider reports tiers, not the people a plan covers, so an included booking
// is one person until it can name them.
const includedMaxPlaces = "1"

// ruleIncluded is true when the visitor holds a tier the class is included for.
func ruleIncluded(tiers string) string {
	return `((SELECT included_tiers FROM cr) && ` + tiers + `)`
}

// ruleAgeRefused is true when the class has an age range and the attendees
// (att, a jsonb array of {first_name, dob}) do not all fit it on day (an SQL
// date: the session's local date), or name nobody: an age rule needs names.
func ruleAgeRefused(att, day string) string {
	return `(((SELECT min_age FROM cr) IS NOT NULL OR (SELECT max_age FROM cr) IS NOT NULL) AND (jsonb_array_length(` + att + `) = 0
  OR EXISTS (SELECT 1 FROM jsonb_array_elements(` + att + `) e WHERE extract(year FROM age(` + day + `, (e->>'dob')::date))
     NOT BETWEEN COALESCE((SELECT min_age FROM cr), 0) AND COALESCE((SELECT max_age FROM cr), 1000))))`
}

// visitorArgs are the two server-read values of a booking statement. A nil
// list is sent as an empty array and no level is public.
func visitorArgs(level string, tiers []string) (string, []string) {
	if level == "" {
		level = levelPublic
	}
	if tiers == nil {
		tiers = []string{}
	}
	return level, tiers
}

// ruleGateSQL says what the class's rule means for a visitor buying toward a
// session: closed (not bookable by this visitor), included (booking is free,
// so there is nothing to buy) or age (the class has an age range, which needs
// named attendees a card checkout does not carry), else empty. $1 session, $2 level, $3 tiers (a
// JSON array).
var ruleGateSQL = `WITH ` + ruleCTE("$1::bigint") + `
SELECT to_jsonb(CASE WHEN ` + ruleNone + ` OR ` + ruleMembersOnly("$2::text", tiersArray("$3")) + ` THEN 'closed'
  WHEN ` + ruleIncluded(tiersArray("$3")) + ` THEN 'included'
  WHEN (SELECT min_age FROM cr) IS NOT NULL OR (SELECT max_age FROM cr) IS NOT NULL THEN 'age' ELSE '' END)`

// ruleGate runs ruleGateSQL.
func ruleGate(session int64, level string, tiers []string) (string, error) {
	level, tiers = visitorArgs(level, tiers)
	var gate string
	err := dbJSON(ruleGateSQL, &gate, session, level, tiers)
	return gate, err
}
