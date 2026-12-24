package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// gateBefore is members_gate.html as 0.1.6 shipped it: the branches that are
// not the course gate must keep rendering exactly this.
const gateBefore = `{{define "section-members_gate"}}<div class="hm-members-gate">
<style>
.hm-members-gate{max-width:30rem;margin:0 auto;padding:1.5rem 1rem;line-height:1.5;text-align:center}
.hm-members-gate .hm-gate-title{margin:0 0 .75rem;font-weight:600}
.hm-members-gate .hm-gate-btn{display:inline-block;padding:.55rem 1.1rem;border:1px solid currentColor;border-radius:.4rem;color:inherit;text-decoration:none}
</style>
{{if eq (print .Content.level) "members"}}<p class="hm-gate-title">This post is for members.</p>
<p><a class="hm-gate-btn" href="/signin?join=1&from={{.Page.Path}}">Join free</a></p>
{{else}}<p class="hm-gate-title">This post is for paying subscribers.</p>
<p><a class="hm-gate-btn" href="/subscribe?from={{.Page.Path}}">See plans</a></p>
{{end}}<p><small>Already a member? <a href="/signin?from={{.Page.Path}}">Sign in</a></small></p>
</div>{{end}}
`

func courseGateHost(t *testing.T, cfg string) (*fakeHost, *model) {
	t.Helper()
	h := newFakeHost(t)
	h.settings = cfg
	m := h.useModel()
	useClock(t, t0)
	h.kv[coursesOnKey] = "1"
	h.entities = []map[string]any{{"id": "les1", "parent_id": "c1"}}
	h.db[sqlCoursePrice] = func(a []any) (string, int64, error) {
		if a[0] != "c1" {
			return "null", 0, nil
		}
		return gateCourseRow(`{"id":7,"amount":0,"currency":"EUR","open":true}`), 0, nil
	}
	return h, m
}

// gateCourseRow is the course price row of course c1 with the given open offer.
func gateCourseRow(offer string) string {
	return `{"id":4,"entity_id":"c1","key":"basics","title":"Basics","open":true,"lessons":3,"previews":1,"offer":` + offer + `,"enrolled":false}`
}

func lessonGate(cookie string) sdk.AccessGateValue {
	return sdk.AccessGateValue{
		Cookies:  map[string]string{"s": cookie},
		Entity:   sdk.EntityRef{ID: "les1", SchemaSlug: "lesson"},
		Required: sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"enrolled"}},
	}
}

func assertCourseGateReadOnly(t *testing.T, h *fakeHost) {
	t.Helper()
	for _, fn := range []string{sdk.FnDBExec, sdk.FnHTTPFetch, sdk.FnMailSend, sdk.FnKVSet} {
		if n := len(h.callsOf(fn)); n != 0 {
			t.Errorf("access.gate made %d %s calls", n, fn)
		}
	}
}

func TestCourseGateAnswer(t *testing.T) {
	for name, status := range map[string]string{"anonymous": "", "member": "active", "pending": "pending"} {
		t.Run(name, func(t *testing.T) {
			h, m := courseGateHost(t, `{}`)
			cookie := ""
			if status != "" {
				cookie = gateSession(t, m, status)
			}
			got := askGate(t, h, lessonGate(cookie))
			if err := coreAcceptsGate(got); err != nil {
				t.Fatal(err)
			}
			if len(got.Plans) != 1 {
				t.Fatalf("plans %+v", got.Plans)
			}
			p := got.Plans[0]
			if p.ID != "course-basics" || p.Name != "Basics" || p.Summary != "Free" || !p.Free || p.Recommended ||
				strings.Join(p.Features, "|") != "3 lessons|1 free preview" {
				t.Fatalf("plan %+v", p)
			}
			if got.SignedIn != (status == "active") || got.ViewerPlan != "" {
				t.Fatalf("signed_in %v viewer %q", got.SignedIn, got.ViewerPlan)
			}
			if got.CheckoutAction != "/p/members/enrol" || got.SignupAction != "/p/members/enrol" {
				t.Fatalf("actions %q %q", got.CheckoutAction, got.SignupAction)
			}
			assertCourseGateReadOnly(t, h)
			assertNoSecrets(t, h.logs, cookie)
		})
	}
}

func TestCourseGateSummary(t *testing.T) {
	synced := `{"id":7,"amount":8900,"currency":"EUR","open":true,"stripe_price_id":"price_1","price_amount":8900,"price_currency":"EUR"}`
	keys := `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	for name, c := range map[string]struct{ cfg, offer, want string }{
		"paid and ready":    {keys, synced, "EUR 89"},
		"paid, half a euro": {keys, strings.Replace(strings.Replace(synced, "8900", "8950", 1), `"price_amount":8900`, `"price_amount":8950`, 1), "EUR 89.50"},
		"free":              {`{}`, `{"id":7,"amount":0,"currency":"EUR","open":true}`, "Free"},
		"paid without keys": {`{}`, synced, "Enrolment opens soon"},
		"paid, unsynced":    {keys, `{"id":7,"amount":8900,"currency":"EUR","open":true}`, "Enrolment opens soon"},
		"no offer":          {keys, `null`, "Enrolment opens soon"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := courseGateHost(t, c.cfg)
			h.db[sqlCoursePrice] = func([]any) (string, int64, error) { return gateCourseRow(c.offer), 0, nil }
			got := askGate(t, h, lessonGate(""))
			if err := coreAcceptsGate(got); err != nil {
				t.Fatal(err)
			}
			if len(got.Plans) != 1 || got.Plans[0].Summary != c.want || !got.Plans[0].Free {
				t.Fatalf("plans %+v", got.Plans)
			}
		})
	}
}

func TestCourseGateFallsBackToTheOldGate(t *testing.T) {
	cases := map[string]func(h *fakeHost, in *sdk.AccessGateValue){
		"courses off":    func(h *fakeHost, in *sdk.AccessGateValue) { h.settings = `{"courses_enabled":"off"}` },
		"auto, no flag":  func(h *fakeHost, in *sdk.AccessGateValue) { delete(h.kv, coursesOnKey) },
		"a post":         func(h *fakeHost, in *sdk.AccessGateValue) { in.Entity.SchemaSlug = "post" },
		"another tier":   func(h *fakeHost, in *sdk.AccessGateValue) { in.Required.Tiers = []string{"pro"} },
		"paid level":     func(h *fakeHost, in *sdk.AccessGateValue) { in.Required = sdk.AccessRequirement{Level: sdk.AccessPaid} },
		"unknown course": func(h *fakeHost, in *sdk.AccessGateValue) { h.entities[0]["parent_id"] = "gone" },
		"root lesson":    func(h *fakeHost, in *sdk.AccessGateValue) { delete(h.entities[0], "parent_id") },
		"entities error": func(h *fakeHost, in *sdk.AccessGateValue) { h.hostErr[sdk.FnEntitiesGet] = errors.New("down") },
		"database error": func(h *fakeHost, in *sdk.AccessGateValue) { h.hostErr[sdk.FnDBQuery] = errors.New("down") },
		"kv error":       func(h *fakeHost, in *sdk.AccessGateValue) { h.hostErr[sdk.FnKVGet] = errors.New("down") },
		"panic": func(h *fakeHost, in *sdk.AccessGateValue) {
			h.db[sqlCoursePrice] = func([]any) (string, int64, error) { panic("boom") }
		},
		"unusable course": func(h *fakeHost, in *sdk.AccessGateValue) {
			h.db[sqlCoursePrice] = func([]any) (string, int64, error) { return `{"key":"b","title":"","lessons":1,"previews":0}`, 0, nil }
		},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			h, _ := courseGateHost(t, `{}`)
			in := lessonGate("")
			mod(h, &in)
			raw, _ := json.Marshal(in)
			h.calls = nil
			out, err := guest.Handle(sdk.AccessGate.Export(), raw)
			if err != nil {
				t.Fatal(err)
			}
			var got sdk.AccessGateValue
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			// Stripe is not set up in this fixture, so the old gate hands the input back.
			if len(got.Plans) != 0 || got.CheckoutAction != "" || got.SignupAction != "" {
				t.Fatalf("answer %s", out)
			}
			assertCourseGateReadOnly(t, h)
		})
	}
}

func TestCourseFeatures(t *testing.T) {
	for _, c := range []struct {
		lessons, previews int
		want              string
	}{{14, 2, "14 lessons|2 free previews"}, {1, 1, "1 lesson|1 free preview"}, {5, 0, "5 lessons"}, {0, 0, "0 lessons"}} {
		if got := strings.Join(courseFeatures(c.lessons, c.previews), "|"); got != c.want {
			t.Errorf("%d/%d: %q, want %q", c.lessons, c.previews, got, c.want)
		}
	}
}

func TestCourseGateSection(t *testing.T) {
	page := map[string]any{"Path": "/courses/c/l"}
	course := map[string]any{
		"level": "tiers", "tiers": []any{"enrolled"}, "signup_action": "/p/members/enrol",
		"plans": []any{map[string]any{"id": "course-basics", "name": "Basics", "summary": "EUR 89", "features": []any{"3 lessons", "1 free preview"}}},
	}
	out := renderData(t, "members_gate", map[string]any{"Content": course, "Page": page})
	noScript(t, out)
	for _, w := range []string{`class="hm-crs-gate"`, "This lesson is part of Basics.", "3 lessons. 1 free preview. EUR 89", `class="hm-crs-btn"`, `href="/enrol?course=basics"`, ">Enrol now</a>", `href="/signin?from=%2fcourses%2fc%2fl"`} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	for _, w := range []string{"See plans", "Join free", "paying subscribers", "no value"} {
		if strings.Contains(out, w) {
			t.Errorf("unexpected %q in %s", w, out)
		}
	}

	before := template.Must(template.New("g").Parse(gateBefore))
	renderBefore := func(data map[string]any) string {
		var b bytes.Buffer
		if err := before.ExecuteTemplate(&b, "section-members_gate", data); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for name, content := range map[string]map[string]any{
		"members":                    {"entity_id": 7, "level": "members"},
		"paid":                       {"entity_id": 7, "level": "paid"},
		"tiers":                      {"entity_id": 7, "level": "tiers", "tiers": []any{"pro"}},
		"no level":                   {},
		"owner tier enrolled":        {"level": "tiers", "tiers": []any{"enrolled"}},
		"enrolled with other action": {"level": "tiers", "tiers": []any{"enrolled"}, "signup_action": "/p/members/signup"},
		"marker on a paid level":     {"level": "paid", "signup_action": "/p/members/enrol"},
	} {
		data := map[string]any{"Content": content, "Page": page}
		if got, want := renderData(t, "members_gate", data), renderBefore(data); got != want {
			t.Errorf("%s: output changed:\n%s\nwas\n%s", name, got, want)
		}
	}
}
