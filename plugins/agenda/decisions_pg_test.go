package main

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const pgDecisionSettings = `{"time_zone":"Europe/Berlin","site_url":"https://example.org","answer_days":14,"notify_email":"owner@example.org","formats":[{"name":"Talk","minutes":30}]}`

var pgDecisionStart = time.Date(2027, 4, 1, 10, 0, 0, 0, time.UTC) // 12:00 in Berlin

var answerLinkRe = regexp.MustCompile(`/cfp-confirm\?token=([0-9a-f]{64})`)

// pgDecisionEnv opens the database with the decision settings, the form key
// and a clock at the start of the story.
func pgDecisionEnv(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	e.use(pgDecisionSettings)
	keyCache = testKey
	t.Cleanup(func() { keyCache = nil })
	fixedClock(t, pgDecisionStart)
	return e
}

// pgTalk seeds a submitted proposal of a new speaker.
func pgTalk(t *testing.T, e *pgEnvT, email string) int64 {
	t.Helper()
	sp := pgSpeaker(t, e, email, "Ada Example", "", "https://example.org")
	return pgProposal(t, e, sp, "Fast pages", "submitted", 1)
}

func pgDecide(t *testing.T, id int64, outcome string, confirm bool) string {
	t.Helper()
	body := `{"proposal_id":` + itoa(id) + `,"outcome":"` + outcome + `","confirm":` + map[bool]string{true: "true", false: "false"}[confirm] + `}`
	return pgPost(t, "/admin/decision", pgOwner, body)
}

// pgCron runs the mail cron at the given time.
func pgCron(at time.Time) {
	clock = func() time.Time { return at }
	sendOutbox(at.Add(time.Minute))
}

// pgAt moves the fixed clock.
func pgAt(t *testing.T, at time.Time) {
	t.Helper()
	fixedClock(t, at)
}

// pgAnswerPost posts an answer with a fresh form token and returns the redirect.
func pgAnswerPost(t *testing.T, tok, action string, at time.Time) string {
	t.Helper()
	pgAt(t, at)
	body := url.Values{"token": {tok}, "action": {action}, "ft": {tokenIssuedAgo(time.Minute)}}.Encode()
	res, err := serve(post("/cfp/answer", body, nil))
	if err != nil || res.Status != 303 {
		t.Fatalf("answer post: %v %d %s", err, res.Status, res.Body)
	}
	return res.Headers["Location"]
}

func (e *pgEnvT) mailTo(to string) (out []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range e.mails {
		if m.To[0] == to {
			out = append(out, m.Subject)
		}
	}
	return out
}

func pgToken(t *testing.T, e *pgEnvT, to string) string {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range e.mails {
		if m.To[0] == to {
			if g := answerLinkRe.FindStringSubmatch(m.Text); g != nil {
				return g[1]
			}
		}
	}
	t.Fatalf("no answer link mailed to %s", to)
	return ""
}

func TestPGDecisionMailOnce(t *testing.T) {
	e := pgDecisionEnv(t)
	id := pgTalk(t, e, "ada@example.org")
	if body := pgDecide(t, id, "accepted", false); !strings.Contains(body, `"changed":true`) {
		t.Errorf("first click = %s", body)
	}
	if body := pgDecide(t, id, "accepted", false); !strings.Contains(body, `"changed":false`) {
		t.Errorf("second click = %s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'decision-accepted' AND proposal_id = $1`, id); n != 1 {
		t.Fatalf("decision-accepted rows = %d, want 1", n)
	}
	e.mailErr = []error{errors.New("smtp down")}
	for i := 0; i < 3; i++ {
		pgCron(pgDecisionStart.Add(time.Duration(i) * 5 * time.Minute))
	}
	if got := e.mailTo("ada@example.org"); len(got) != 1 || got[0] != "Your talk is in" {
		t.Errorf("mails across 3 runs = %v, want one acceptance mail", got)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'decision-accepted' AND sent_at IS NOT NULL`); n != 1 {
		t.Errorf("sent rows = %d", n)
	}
}

func TestPGDecisionChangeBeforeSend(t *testing.T) {
	e := pgDecisionEnv(t)
	id := pgTalk(t, e, "ada@example.org")
	pgDecide(t, id, "accepted", false)
	pgAt(t, pgDecisionStart.Add(time.Minute))
	pgDecide(t, id, "waitlisted", false)
	pgCron(pgDecisionStart.Add(2 * time.Minute))
	pgCron(pgDecisionStart.Add(7 * time.Minute))
	if got := e.mailTo("ada@example.org"); len(got) != 1 || got[0] != "About your proposal" {
		t.Fatalf("mails = %v, want only the waitlist mail", got)
	}
	if strings.Contains(e.mails[0].Text, "cfp-confirm") {
		t.Error("the waitlist mail carries an answer link")
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'decision-accepted'`); n != 0 {
		t.Errorf("the unsent acceptance row was kept: %d", n)
	}
	if st := text(t, e, `SELECT status FROM proposals WHERE id = $1`, id); st != "waitlisted" {
		t.Errorf("status = %s", st)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE purpose = 'answer'`); n != 0 {
		t.Errorf("answer tokens = %d", n)
	}
}

func TestPGDecisionChangeAfterSendNeedsConfirm(t *testing.T) {
	e := pgDecisionEnv(t)
	id := pgTalk(t, e, "ada@example.org")
	pgDecide(t, id, "accepted", false)
	pgCron(pgDecisionStart)
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE purpose = 'answer'`); n != 1 {
		t.Fatalf("answer tokens after the mail = %d", n)
	}
	pgAt(t, pgDecisionStart.Add(time.Hour))
	if body := pgDecide(t, id, "declined", false); !strings.Contains(body, `"needs_confirm":true`) || !strings.Contains(body, `"ok":false`) {
		t.Fatalf("without confirm = %s", body)
	}
	if st := text(t, e, `SELECT status FROM proposals WHERE id = $1`, id); st != "accepted" {
		t.Errorf("status after a refused change = %s", st)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'decision-declined'`); n != 0 {
		t.Errorf("a mail was queued without confirm: %d", n)
	}
	if body := pgDecide(t, id, "declined", true); !strings.Contains(body, `"changed":true`) {
		t.Fatalf("with confirm = %s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE purpose = 'answer'`); n != 0 {
		t.Errorf("old answer tokens kept: %d", n)
	}
	pgCron(pgDecisionStart.Add(2 * time.Hour))
	if got := e.mailTo("ada@example.org"); len(got) != 2 || got[1] != "About your proposal" {
		t.Errorf("mails = %v", got)
	}
	// The old link is dead.
	old := pgToken(t, e, "ada@example.org")
	if loc := pgAnswerPost(t, old, "confirm", pgDecisionStart.Add(3*time.Hour)); !strings.Contains(loc, "cfp=expired") {
		t.Errorf("old link = %s", loc)
	}
}

func TestPGAnswerTokens(t *testing.T) {
	e := pgDecisionEnv(t)
	id := pgTalk(t, e, "ada@example.org")
	pgDecide(t, id, "accepted", false)
	pgCron(pgDecisionStart)
	tok := pgToken(t, e, "ada@example.org")
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE purpose = 'answer' AND length(hash) = 32 AND hash = sha256(convert_to($1, 'UTF8'))`, tok); n != 1 {
		t.Fatalf("hashed answer tokens = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE encode(hash, 'hex') = $1`, tok); n != 0 {
		t.Error("the raw token is stored")
	}
	raw := `SELECT count(*) FROM (SELECT row_to_json(x)::text AS j FROM outbox x UNION ALL SELECT row_to_json(x)::text FROM proposals x
	  UNION ALL SELECT row_to_json(x)::text FROM decisions x UNION ALL SELECT row_to_json(x)::text FROM speakers_map x) r WHERE j LIKE '%' || $1 || '%'`
	if n := count(t, e, raw, tok); n != 0 {
		t.Errorf("the raw token is in %d rows", n)
	}
	// answer_by = local day 2027-04-01 + 14; the link works until local midnight after it.
	if st := text(t, e, `SELECT answer_by::text FROM proposals WHERE id = $1`, id); st != "2027-04-15" {
		t.Errorf("answer_by = %s", st)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE purpose = 'answer' AND expires_at = '2027-04-15T22:00:00Z'`); n != 1 {
		t.Errorf("expires_at is not local midnight after answer_by")
	}

	// A reminder gets its own token; answering with either kills the other.
	pgAt(t, time.Date(2027, 4, 10, 10, 0, 0, 0, time.UTC))
	tidy(clock())
	pgCron(clock())
	if got := e.mailTo("ada@example.org"); len(got) != 2 || got[1] != "Please answer about your talk" {
		t.Fatalf("mails = %v", got)
	}
	e.mu.Lock()
	remTok := answerLinkRe.FindStringSubmatch(e.mails[len(e.mails)-1].Text)[1]
	e.mu.Unlock()
	if remTok == tok {
		t.Fatal("the reminder reuses the first token")
	}

	if loc := pgAnswerPost(t, tok, "confirm", time.Date(2027, 4, 11, 9, 0, 0, 0, time.UTC)); loc != "/cfp-confirm?cfp=confirmed&token="+tok {
		t.Errorf("confirm = %s", loc)
	}
	if st := text(t, e, `SELECT status FROM proposals WHERE id = $1`, id); st != "confirmed" {
		t.Errorf("status = %s", st)
	}
	if a := text(t, e, `SELECT answer FROM decisions WHERE proposal_id = $1`, id); a != "confirmed" {
		t.Errorf("answer = %s", a)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE hash = sha256(convert_to($1, 'UTF8')) AND used_at IS NOT NULL`, tok); n != 1 {
		t.Errorf("used token rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'answer-received' AND ref = 'confirmed'`); n != 1 {
		t.Errorf("answer-received rows = %d", n)
	}
	if loc := pgAnswerPost(t, tok, "decline", time.Date(2027, 4, 11, 9, 1, 0, 0, time.UTC)); !strings.Contains(loc, "cfp=answered") {
		t.Errorf("second answer = %s", loc)
	}
	if loc := pgAnswerPost(t, remTok, "decline", time.Date(2027, 4, 11, 9, 2, 0, 0, time.UTC)); !strings.Contains(loc, "cfp=answered") {
		t.Errorf("reminder token after the answer = %s", loc)
	}
	if st := text(t, e, `SELECT status FROM proposals WHERE id = $1`, id); st != "confirmed" {
		t.Errorf("status after refused answers = %s", st)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'answer-received'`); n != 1 {
		t.Errorf("answer-received rows = %d, want 1", n)
	}

	// Expiry: the last second before local midnight works, midnight does not.
	late := pgTalk(t, e, "bob@example.org")
	pgAt(t, pgDecisionStart)
	pgDecide(t, late, "accepted", false)
	pgCron(pgDecisionStart)
	lateTok := pgToken(t, e, "bob@example.org")
	if loc := pgAnswerPost(t, lateTok, "confirm", time.Date(2027, 4, 15, 22, 0, 0, 0, time.UTC)); !strings.Contains(loc, "cfp=expired") {
		t.Errorf("at midnight = %s", loc)
	}
	if st := text(t, e, `SELECT status FROM proposals WHERE id = $1`, late); st != "accepted" {
		t.Errorf("an expired answer changed the status to %s", st)
	}
	if loc := pgAnswerPost(t, lateTok, "confirm", time.Date(2027, 4, 15, 21, 59, 59, 0, time.UTC)); !strings.Contains(loc, "cfp=confirmed") {
		t.Errorf("before midnight = %s", loc)
	}
	if loc := pgAnswerPost(t, strings.Repeat("c", 64), "confirm", time.Date(2027, 4, 12, 9, 0, 0, 0, time.UTC)); !strings.Contains(loc, "cfp=expired") {
		t.Errorf("unknown token = %s", loc)
	}
}

func TestPGAnswerDeclineWithdraws(t *testing.T) {
	e := pgDecisionEnv(t)
	id := pgTalk(t, e, "ada@example.org")
	pgDecide(t, id, "accepted", false)
	pgCron(pgDecisionStart)
	tok := pgToken(t, e, "ada@example.org")
	if loc := pgAnswerPost(t, tok, "decline", pgDecisionStart.Add(time.Hour)); loc != "/cfp-confirm?cfp=declined&token="+tok {
		t.Fatalf("decline = %s", loc)
	}
	if st := text(t, e, `SELECT status FROM proposals WHERE id = $1`, id); st != "withdrawn" {
		t.Errorf("status = %s", st)
	}
	if a := text(t, e, `SELECT answer FROM decisions WHERE proposal_id = $1`, id); a != "declined" {
		t.Errorf("answer = %s", a)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'answer-received'`); n != 1 {
		t.Fatalf("answer-received rows = %d", n)
	}
	pgCron(pgDecisionStart.Add(2 * time.Hour))
	pgCron(pgDecisionStart.Add(3 * time.Hour))
	if got := e.mailTo("owner@example.org"); len(got) != 1 || got[0] != "A speaker answered" {
		t.Errorf("owner mails = %v", got)
	}
	// The slot is free again: a one-proposal speaker can send another.
	if _, err := insertProposal(pgInput("ada@example.org"), 1, clock()); err != nil {
		t.Errorf("the withdrawn slot was not freed: %v", err)
	}
}

func TestPGRemindersSchedule(t *testing.T) {
	e := pgDecisionEnv(t)
	waiting := pgTalk(t, e, "ada@example.org")
	early := pgTalk(t, e, "bob@example.org")
	pgDecide(t, waiting, "accepted", false)
	pgDecide(t, early, "accepted", false)
	pgCron(pgDecisionStart)
	bobTok := pgToken(t, e, "bob@example.org")
	var adaDays, bobDays []string
	seen := map[string]int{}
	for d := 1; d <= 16; d++ { // 2 April to 17 April, 12:00 local each day
		at := pgDecisionStart.AddDate(0, 0, d)
		pgAt(t, at)
		if d == 8 { // 9 April: Bob answers after his first reminder
			pgAnswerPost(t, bobTok, "confirm", at.Add(time.Hour))
			pgAt(t, at)
		}
		tidy(at)
		pgCron(at)
		for _, c := range []struct {
			to   string
			days *[]string
		}{{"ada@example.org", &adaDays}, {"bob@example.org", &bobDays}} {
			got := e.mailTo(c.to)
			n := 0
			for _, s := range got {
				if s == "Please answer about your talk" {
					n++
				}
			}
			if n > seen[c.to] {
				*c.days = append(*c.days, at.Format("2006-01-02"))
				seen[c.to] = n
			}
		}
	}
	// answer_by is 15 April: 7 days left on 8 April, 2 days left on 13 April.
	if got := strings.Join(adaDays, ","); got != "2027-04-08,2027-04-13" {
		t.Errorf("unanswered speaker's reminders on %s", got)
	}
	if got := strings.Join(bobDays, ","); got != "2027-04-08" {
		t.Errorf("speaker who answered on 9 April got reminders on %s", got)
	}
	if n := count(t, e, `SELECT count(*) FROM outbox WHERE mail = 'answer-reminder' AND proposal_id = $1`, waiting); n != 2 {
		t.Errorf("reminder rows = %d, want 2 (d7 and d2)", n)
	}
}
