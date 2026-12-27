package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The person form posts to POST /prefs with a `person` field (add, edit,
// remove or answers): the plugin is at the SDK's route limit, so people share
// the route. servePrefs calls servePersonForm once the CSRF token and the
// session are checked. The form never carries a price, a quantity or an age
// limit: those come from the tier. Sealed values (emergency contact, medical
// notes, sensitive answers) are sealed on the way in and never echoed back,
// logged or put in an address.

const peopleBack = pathAccount + "#people"

const (
	maxMedicalRunes = 2000
	maxPersonName   = 80
	maxDOBYears     = 120
)

// personBack answers a 303 to the people block, with an error code.
func personBack(slug, code string) sdk.HTTPResponse {
	q := url.Values{}
	if slug != "" {
		q.Set("join", slug)
	}
	if code != "" {
		q.Set("e", code)
	}
	to := pathAccount
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	return see(to + "#people")
}

// parseDOB reads YYYY-MM-DD or DD/MM/YYYY; not in the future, not over 120 years.
func parseDOB(raw string, at time.Time) (string, *time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, true
	}
	var t time.Time
	var err error
	if strings.Contains(raw, "/") {
		t, err = time.Parse("02/01/2006", raw)
	} else {
		t, err = time.Parse("2006-01-02", raw)
	}
	if err != nil {
		return "", nil, false
	}
	today := utcDate(at.UTC().Year(), int(at.UTC().Month()), at.UTC().Day())
	if t.After(today) || ageOn(t, today) > maxDOBYears {
		return "", nil, false
	}
	return t.Format("2006-01-02"), &t, true
}

// answerInput is one posted registration answer.
type answerInput struct {
	key, value string
	sensitive  bool
	clear      bool
}

// personInput is a checked person form.
type personInput struct {
	name                         string
	dob                          *string
	dobAt                        *time.Time
	emergencyName, emergencyTel  string
	medical                      string
	clearEmergency, clearMedical bool
	photo, parental, conduct     bool
	answers                      []answerInput
}

// answersOf reads the posted a_<key> values of the fields (office-only ones
// are never read), checked against each field's rule.
func answersOf(form url.Values, fields []directoryField) ([]answerInput, bool) {
	var out []answerInput
	for _, f := range fields {
		if f.OfficeOnly {
			continue
		}
		in := answerInput{key: f.Key, sensitive: f.Sensitive, clear: form.Get("clear_a_"+f.Key) == "1"}
		var vals []string
		for _, raw := range form["a_"+f.Key] {
			v := strings.TrimSpace(raw)
			if v == "" {
				continue
			}
			v, ok := cleanListingValue(f, v)
			if !ok {
				return nil, false
			}
			if !slices.Contains(vals, v) {
				vals = append(vals, v)
			}
		}
		if len(vals) > 1 && f.Kind != "multi_select" {
			return nil, false
		}
		in.value = strings.Join(vals, ", ")
		if in.value != "" || in.clear {
			out = append(out, in)
		}
	}
	return out, true
}

// parsePersonInput checks the form of add and edit; code names the first
// problem, "" when the form is fine. t is the tier the person is on, if any.
func parsePersonInput(form url.Values, s settings, d dirFields, t *tier, payerName string) (personInput, string) {
	var in personInput
	in.name = oneLine(form.Get("name"))
	if in.name == "" && form.Get("payer") == "1" {
		in.name = payerName
	}
	if n := len([]rune(in.name)); n < 1 || n > maxPersonName {
		return in, "name"
	}
	var ok bool
	var dob string
	dob, in.dobAt, ok = parseDOB(form.Get("dob"), now())
	if !ok {
		return in, "dob"
	}
	if in.dobAt != nil {
		in.dob = &dob
	}
	if t != nil && (t.MinAge != nil || t.MaxAge != nil) && in.dobAt == nil {
		return in, "dob"
	}
	in.photo = form.Get("photo") == "1"
	in.parental = form.Get("parental") == "1"
	if in.dobAt != nil && !adult(*in.dobAt, now()) && !in.parental {
		return in, "parental"
	}
	in.conduct = form.Get("conduct") == "1"
	if s.conductVersion() > 0 && !in.conduct {
		return in, "conduct"
	}
	in.emergencyName, in.emergencyTel = oneLine(form.Get("emergency_name")), strings.TrimSpace(form.Get("emergency_phone"))
	if (in.emergencyName != "" || in.emergencyTel != "") &&
		(in.emergencyName == "" || len([]rune(in.emergencyName)) > maxPersonName || !phoneRe.MatchString(in.emergencyTel)) {
		return in, "emergency"
	}
	in.medical = strings.TrimSpace(form.Get("medical"))
	if len([]rune(in.medical)) > maxMedicalRunes {
		return in, "medical"
	}
	in.clearEmergency, in.clearMedical = form.Get("clear_emergency") == "1", form.Get("clear_medical") == "1"
	if in.answers, ok = answersOf(form, d.registration(scopeEachPerson)); !ok {
		return in, "answer"
	}
	return in, ""
}

// servePersonForm answers a /prefs post whose person field is add, edit,
// remove or answers.
func servePersonForm(form url.Values, sess *session) sdk.HTTPResponse {
	action := form.Get("person")
	if !slices.Contains([]string{"add", "edit", "remove", "answers"}, action) {
		return plain(http.StatusBadRequest, "bad request")
	}
	s, err := loadSettings()
	if err != nil {
		logWarn("person: settings " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	slug := form.Get("household")
	if action == "answers" {
		return savePayerAnswers(form, sess, s, slug)
	}
	people, err := peopleOf(sess.MemberID)
	if err != nil {
		logWarn("person: list " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if action == "remove" {
		return removePersonForm(form, sess, s, people, slug)
	}
	d := normaliseFields(s.DirectoryFields)
	var existing *person
	var t *tier
	live, err := liveHouseholdTier(sess.MemberID, s)
	if err != nil {
		logWarn("person: plan " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if action == "edit" {
		id := formID(form.Get("id"))
		if i := slices.IndexFunc(people, func(p person) bool { return p.ID == id }); i >= 0 {
			existing = &people[i]
		} else {
			return plain(http.StatusNotFound, "not found")
		}
		if existing.TierID != nil {
			if t, err = tierByID(*existing.TierID); err != nil {
				logWarn("person: tier " + hostCode(err))
				return plain(http.StatusServiceUnavailable, "try again later")
			}
		}
		if live != nil {
			t = live
		}
	} else if live != nil {
		t = live // the plan's own tier, whatever the form says
	} else if slug != "" {
		if t, err = tierBySlug(slug); err != nil {
			logWarn("person: tier " + hostCode(err))
			return plain(http.StatusServiceUnavailable, "try again later")
		}
		if t == nil || t.Archived || !t.household() {
			return personBack("", "tier")
		}
	}
	payer := action == "add" && form.Get("payer") == "1"
	if payer && slices.ContainsFunc(people, func(p person) bool { return p.IsPayer }) {
		return personBack(slug, "payer")
	}
	payerName := ""
	if payer && strings.TrimSpace(form.Get("name")) == "" {
		payerName = memberName(sess.MemberID)
	}
	in, code := parsePersonInput(form, s, d, t, payerName)
	if code != "" {
		return personBack(slug, code)
	}
	if live != nil && existing != nil && !sameDOB(existing.DOB, in.dob) {
		return personBack(slug, "dob") // a paid plan's birth dates do not change
	}
	if code := householdFit(t, people, existing, in, s); code != "" {
		return personBack(slug, code)
	}
	var tierID *int64
	if t != nil {
		tierID = &t.ID
	}
	if action == "edit" {
		return editPerson(sess, s, existing, in)
	}
	id, err := addPerson(sess.MemberID, in.name, in.dob, tierID, payer)
	switch {
	case errors.Is(err, errPeopleFull):
		return personBack(slug, "full")
	case err != nil:
		logWarn("person: add " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if err := storePersonDetails(sess.MemberID, id, s, in); err != nil {
		logWarn("person: details " + hostCode(err))
		if err := removePerson(sess.MemberID, id); err != nil {
			logWarn("person: rollback " + hostCode(err))
		}
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	// A live per-person plan is billed for one more; a Stripe failure undoes the add.
	if err := syncQuantity(sess.MemberID, s, len(people)+1, id); err != nil {
		logWarn("person: quantity " + hostCode(err))
		if err := removePerson(sess.MemberID, id); err != nil {
			logWarn("person: rollback " + hostCode(err))
		}
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "prefs", "person_added")
	return see(peopleBack)
}

func sameDOB(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// liveHouseholdTier is the household tier of the member's live plan, nil when
// there is none.
func liveHouseholdTier(memberID int64, s settings) (*tier, error) {
	plan, err := planOf(memberID)
	if err != nil || plan.Tier == "" || !liveSubscription(plan, now(), s.graceDays()) {
		return nil, err
	}
	t, err := tierBySlug(plan.Tier)
	if err != nil || t == nil || !t.household() {
		return nil, err
	}
	return t, nil
}

// householdFit runs the checkout checks on an added or edited person: the age
// limits of tier t and, on a family tier, the adult cap over everybody. code
// names the first problem, "" when the person fits.
func householdFit(t *tier, people []person, existing *person, in personInput, s settings) string {
	if t == nil || !t.household() {
		return ""
	}
	month, day := s.ageCutoff()
	if ok, _ := eligible(*t, in.dobAt, seasonCutoff(month, day, now())); !ok {
		return "age"
	}
	if t.Pricing == pricingFamily && t.MaxAdults != nil {
		others := slices.DeleteFunc(slices.Clone(people), func(p person) bool { return existing != nil && p.ID == existing.ID })
		n := countAdults(others, now())
		if in.dobAt == nil || adult(*in.dobAt, now()) {
			n++
		}
		if n > *t.MaxAdults {
			return "adults"
		}
	}
	return ""
}

// formID reads a positive id, 0 when it is not one.
func formID(raw string) int64 {
	var n int64
	for _, c := range raw {
		if c < '0' || c > '9' || n > 1<<50 {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

func editPerson(sess *session, s settings, p *person, in personInput) sdk.HTTPResponse {
	if err := savePerson(sess.MemberID, p.ID, in.name, in.dob, p.TierID); err != nil {
		if errors.Is(err, errNoPerson) {
			return plain(http.StatusNotFound, "not found")
		}
		logWarn("person: edit " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if err := storePersonDetails(sess.MemberID, p.ID, s, in); err != nil {
		logWarn("person: details " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "prefs", "person_edited")
	return see(peopleBack)
}

func removePersonForm(form url.Values, sess *session, s settings, people []person, slug string) sdk.HTTPResponse {
	id := formID(form.Get("id"))
	if !slices.ContainsFunc(people, func(p person) bool { return p.ID == id }) {
		return plain(http.StatusNotFound, "not found")
	}
	// A live per-person plan is billed for one less first; then the person goes.
	switch err := syncQuantity(sess.MemberID, s, len(people)-1, id); {
	case errors.Is(err, errLastPerson):
		return personBack(slug, "last")
	case err != nil:
		logWarn("person: quantity " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if err := removePerson(sess.MemberID, id); err != nil {
		if errors.Is(err, errNoPerson) {
			return plain(http.StatusNotFound, "not found")
		}
		logWarn("person: quantity " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "prefs", "person_removed")
	return see(peopleBack)
}

// storePersonDetails writes the consents, answers and sealed built-ins of a
// person. Nothing is stored unsealed: a seal error fails the whole step.
func storePersonDetails(memberID, id int64, s settings, in personInput) error {
	if err := storeConsents(memberID, id, s, in); err != nil {
		return err
	}
	pid := &id
	for _, a := range in.answers {
		if err := storeAnswer(memberID, pid, "person", id, a); err != nil {
			return err
		}
	}
	if err := sealBuiltin(memberID, id, "emergency", emergencyJSON(in), in.clearEmergency); err != nil {
		return err
	}
	return sealBuiltin(memberID, id, "medical", in.medical, in.clearMedical)
}

func emergencyJSON(in personInput) string {
	if in.emergencyName == "" {
		return ""
	}
	b, _ := json.Marshal(map[string]string{"name": in.emergencyName, "phone": in.emergencyTel})
	return string(b)
}

// sealBuiltin seals a built-in detail and stores it; an empty value keeps the
// stored one unless clear is set.
func sealBuiltin(memberID, id int64, field, plainText string, clear bool) error {
	if plainText == "" {
		if clear {
			return setPersonSealed(memberID, id, field, "")
		}
		return nil
	}
	sealed, err := sealValue(plainText, sealContext("person", id, field))
	if err != nil {
		return err
	}
	return setPersonSealed(memberID, id, field, sealed)
}

func storeConsents(memberID, id int64, s settings, in personInput) error {
	if err := saveConsent(memberID, id, "photo", in.photo, 0); err != nil {
		return err
	}
	if in.dobAt != nil && !adult(*in.dobAt, now()) {
		if err := saveConsent(memberID, id, "parental", in.parental, s.conductVersion()); err != nil {
			return err
		}
	}
	if s.conductVersion() > 0 {
		return saveConsent(memberID, id, "conduct", in.conduct, s.conductVersion())
	}
	return nil
}

// storeAnswer saves one answer: sealed (context kind:id:key) when the field is
// sensitive, deleted when cleared. A sensitive answer left blank is kept.
func storeAnswer(memberID int64, personID *int64, kind string, owner int64, a answerInput) error {
	if a.value == "" {
		if a.clear {
			return deleteAnswer(memberID, personID, a.key)
		}
		return nil
	}
	if !a.sensitive {
		return saveAnswer(memberID, personID, a.key, a.value, "")
	}
	sealed, err := sealValue(a.value, sealContext(kind, owner, a.key))
	if err != nil {
		return err
	}
	return saveAnswer(memberID, personID, a.key, "", sealed)
}

// savePayerAnswers answers person=answers: the questions asked once per membership.
func savePayerAnswers(form url.Values, sess *session, s settings, slug string) sdk.HTTPResponse {
	answers, ok := answersOf(form, normaliseFields(s.DirectoryFields).registration(scopePayer))
	if !ok {
		return personBack(slug, "answer")
	}
	for _, a := range answers {
		if err := storeAnswer(sess.MemberID, nil, "member", sess.MemberID, a); err != nil {
			logWarn("person: answers " + hostCode(err))
			return plain(http.StatusServiceUnavailable, "try again later")
		}
	}
	logEvent(sess.MemberID, "prefs", "payer_answers_saved")
	return see(peopleBack)
}
