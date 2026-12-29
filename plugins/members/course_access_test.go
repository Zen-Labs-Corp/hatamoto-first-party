package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// courseCheck runs accessCheck for an active member with the given plan.
type courseCheck struct {
	h *fakeHost
}

func newCourseCheck(t *testing.T, settingsJSON string, flag bool, plan planState) *courseCheck {
	t.Helper()
	h := newFakeHost(t)
	m := h.useModel()
	useClock(t, t0)
	h.settings = settingsJSON
	if flag {
		h.kv[coursesOnKey] = "1"
	}
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active"})
	m.plans[1] = plan
	h.entities = []map[string]any{{"id": "les1", "parent_id": "c1"}, {"id": "root1"}}
	return &courseCheck{h: h}
}

func (c *courseCheck) run(t *testing.T, schema, id string, tiers ...string) sdk.AccessCheckValue {
	t.Helper()
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	writes := len(c.h.callsOf(sdk.FnDBExec)) + len(c.h.callsOf(sdk.FnKVSet))
	out, err := accessCheck(sdk.AccessCheckValue{
		Cookies:  map[string]string{"s": raw},
		Entity:   sdk.EntityRef{ID: id, SchemaSlug: schema},
		Required: sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: tiers},
	})
	if err != nil {
		t.Fatalf("accessCheck returned %v", err)
	}
	if n := len(c.h.callsOf(sdk.FnDBExec)) + len(c.h.callsOf(sdk.FnKVSet)) - writes; n != 0 {
		t.Fatalf("access.check wrote %d times", n)
	}
	return out
}

func (c *courseCheck) enrolled(fn func(a []any) (string, error)) {
	c.h.db[sqlCourseEnrolled] = func(a []any) (string, int64, error) { s, err := fn(a); return s, 0, err }
}

func (c *courseCheck) keyEnrolled(fn func(a []any) (string, error)) {
	c.h.db[sqlCourseKeyEnrolled] = func(a []any) (string, int64, error) { s, err := fn(a); return s, 0, err }
}

func yes([]any) (string, error) { return "true", nil }
func no([]any) (string, error)  { return "false", nil }

func (c *courseCheck) courseCalls() int {
	n := len(c.h.callsOf(sdk.FnEntitiesGet))
	for _, k := range c.h.calls {
		if k.sql == sqlCourseEnrolled || k.sql == sqlCourseKeyEnrolled {
			n++
		}
	}
	return n
}

var proPlan = planState{Tier: "pro", Status: "active"}

func TestCourseAccessOffMakesNoCourseCall(t *testing.T) {
	for name, cfg := range map[string]struct {
		json string
		flag bool
	}{"off": {`{"courses_enabled":"off"}`, true}, "auto without flag": {`{}`, false}} {
		t.Run(name, func(t *testing.T) {
			c := newCourseCheck(t, cfg.json, cfg.flag, planState{})
			if out := c.run(t, "lesson", "les1", "enrolled"); out.Granted {
				t.Fatal("granted")
			}
			if out := c.run(t, "post", "p1", "course-basics"); out.Granted {
				t.Fatal("granted")
			}
			if n := c.courseCalls(); n != 0 {
				t.Fatalf("%d course calls", n)
			}
		})
	}
}

func TestCourseAccessOwnerTierEnrolledOnPostIsOrdinary(t *testing.T) {
	c := newCourseCheck(t, `{}`, true, planState{Tier: "enrolled", Status: "active"})
	if out := c.run(t, "post", "p1", "enrolled"); !out.Granted {
		t.Fatal("owner tier enrolled on a post must grant its holder")
	}
	if n := c.courseCalls(); n != 0 {
		t.Fatalf("%d course calls for a post", n)
	}
}

// TestCourseAccessEnrolledOnNonLessonStaysClosed: the enrolled choice means the
// course of a lesson. On a page or post it has no course to check, so it
// grants nobody, an enrolled student included (it fails closed, no leak).
func TestCourseAccessEnrolledOnNonLessonStaysClosed(t *testing.T) {
	c := newCourseCheck(t, `{}`, true, planState{})
	c.enrolled(yes)
	if out := c.run(t, "page", "p1", "enrolled"); out.Granted {
		t.Fatal("an enrolled student was granted a page locked with the enrolled choice")
	}
}

func TestCourseAccessEnrolledLesson(t *testing.T) {
	cases := []struct {
		name  string
		plan  planState
		tiers []string
		db    func([]any) (string, error)
		id    string
		want  bool
	}{
		{"enrolled in the parent", planState{}, []string{"enrolled"}, yes, "les1", true},
		{"not enrolled there", planState{}, []string{"enrolled"}, no, "les1", false},
		{"subscriber without enrolment", proPlan, []string{"enrolled"}, no, "les1", false},
		{"owner tier beside enrolled", proPlan, []string{"enrolled", "pro"}, no, "les1", true},
		{"root lesson", planState{}, []string{"enrolled"}, yes, "root1", true},
	}
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) {
			c := newCourseCheck(t, `{}`, true, k.plan)
			var args []any
			c.enrolled(func(a []any) (string, error) { args = a; return k.db(a) })
			if out := c.run(t, "lesson", k.id, k.tiers...); out.Granted != k.want {
				t.Fatalf("granted %v, want %v", out.Granted, k.want)
			}
			if len(c.h.callsOf(sdk.FnEntitiesGet)) != 1 || len(args) != 3 {
				t.Fatalf("calls: %d entities.get, args %v", len(c.h.callsOf(sdk.FnEntitiesGet)), args)
			}
			if k.id == "root1" && args[1] != "" || k.id == "les1" && args[1] != "c1" {
				t.Fatalf("course argument %v", args[1])
			}
		})
	}
}

func TestCourseAccessFailsClosed(t *testing.T) {
	boom := &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	t.Run("entities.get", func(t *testing.T) {
		c := newCourseCheck(t, `{}`, true, proPlan)
		c.h.hostErr[sdk.FnEntitiesGet] = boom
		if out := c.run(t, "lesson", "les1", "enrolled", "pro"); out.Granted {
			t.Fatal("granted")
		}
	})
	t.Run("database", func(t *testing.T) {
		c := newCourseCheck(t, `{}`, true, planState{})
		c.enrolled(func([]any) (string, error) { return "", boom })
		if out := c.run(t, "lesson", "les1", "enrolled"); out.Granted {
			t.Fatal("granted")
		}
	})
	t.Run("kv", func(t *testing.T) {
		c := newCourseCheck(t, `{}`, true, proPlan)
		c.h.hostErr[sdk.FnKVGet] = boom
		if out := c.run(t, "lesson", "les1", "enrolled", "pro"); out.Granted {
			t.Fatal("granted")
		}
	})
	t.Run("panic", func(t *testing.T) {
		c := newCourseCheck(t, `{}`, true, planState{})
		c.enrolled(func([]any) (string, error) { panic("boom") })
		if out := c.run(t, "lesson", "les1", "enrolled"); out.Granted {
			t.Fatal("granted")
		}
	})
}

func TestCourseAccessMediaRequestSkipsCourses(t *testing.T) {
	c := newCourseCheck(t, `{}`, true, planState{})
	raw, _, _ := createSession(1)
	out, err := accessCheck(sdk.AccessCheckValue{
		Cookies: map[string]string{"s": raw}, Media: &sdk.MediaRef{ID: "m1"},
		Required: sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"enrolled"}},
	})
	if err != nil || out.Granted || c.courseCalls() != 0 {
		t.Fatalf("%+v %v, %d course calls", out, err, c.courseCalls())
	}
}

func TestCourseAccessCourseKeyTier(t *testing.T) {
	cases := []struct {
		name  string
		plan  planState
		tiers []string
		db    func([]any) (string, error)
		want  bool
	}{
		{"enrolled in that course", planState{}, []string{"course-basics"}, yes, true},
		{"enrolled elsewhere, revoked or ended", planState{}, []string{"course-basics"}, no, false},
		{"owner tier beside it", proPlan, []string{"course-basics", "pro"}, no, true},
	}
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) {
			c := newCourseCheck(t, `{}`, true, k.plan)
			var args []any
			c.keyEnrolled(func(a []any) (string, error) { args = a; return k.db(a) })
			if out := c.run(t, "post", "p1", k.tiers...); out.Granted != k.want {
				t.Fatalf("granted %v, want %v", out.Granted, k.want)
			}
			if len(c.h.callsOf(sdk.FnEntitiesGet)) != 0 || args[1] != `["basics"]` {
				t.Fatalf("entities.get %d, args %v", len(c.h.callsOf(sdk.FnEntitiesGet)), args)
			}
		})
	}
	t.Run("database error", func(t *testing.T) {
		c := newCourseCheck(t, `{}`, true, planState{})
		c.keyEnrolled(func([]any) (string, error) { return "", errors.New("down") })
		if out := c.run(t, "post", "p1", "course-basics"); out.Granted {
			t.Fatal("granted")
		}
	})
	t.Run("no course slug adds no call", func(t *testing.T) {
		c := newCourseCheck(t, `{}`, true, proPlan)
		before := len(c.h.calls)
		if out := c.run(t, "post", "p1", "pro", "course-"); !out.Granted {
			t.Fatal("pro not granted")
		}
		for _, k := range c.h.calls[before:] {
			if k.fn == sdk.FnKVGet || k.sql == sqlCourseKeyEnrolled {
				t.Fatalf("extra call %s", k.fn)
			}
		}
	})
}

func TestCourseOptions(t *testing.T) {
	const src = "ext.members.access_options"
	tiers := []tier{{Slug: "pro", Name: "Pro"}}
	setup := func(t *testing.T, cfg string, flag bool) *fakeHost {
		h := newFakeHost(t)
		h.settings = cfg
		if flag {
			h.kv[coursesOnKey] = "1"
		}
		useTierList(h, tiers)
		h.db[sqlCourseOptions] = func([]any) (string, int64, error) {
			return `[{"key":"basics","title":"Basics"},{"key":"adv","title":"Advanced"}]`, 0, nil
		}
		return h
	}
	get := func(t *testing.T, limit int) []sdk.BuilderDataItem {
		return optionsFor(t, sdk.BuilderDataQuery{ID: "a", Source: src, Limit: limit})["a"].Items
	}
	t.Run("off", func(t *testing.T) {
		h := setup(t, `{"courses_enabled":"off"}`, true)
		if s := optionTitles(get(t, 1000)); s != "Members=members/,Paid subscribers=paid/,Pro=tiers/pro" {
			t.Fatal(s)
		}
		for _, k := range h.calls {
			if k.sql == sqlCourseOptions {
				t.Fatal("course_map read while off")
			}
		}
	})
	t.Run("on", func(t *testing.T) {
		setup(t, `{}`, true)
		want := "Members=members/,Paid subscribers=paid/,Pro=tiers/pro,Students of this lesson's course (lessons only)=tiers/enrolled,Students of Basics=tiers/course-basics,Students of Advanced=tiers/course-adv"
		if s := optionTitles(get(t, 1000)); s != want {
			t.Fatal(s)
		}
	})
	t.Run("cap cuts per-course items first", func(t *testing.T) {
		setup(t, `{}`, true)
		if s := optionTitles(get(t, 4)); !strings.HasSuffix(s, "enrolled") || strings.Contains(s, "course-") {
			t.Fatal(s)
		}
		if s := optionTitles(get(t, 3)); strings.Contains(s, "enrolled") {
			t.Fatal(s)
		}
	})
	t.Run("course_map error", func(t *testing.T) {
		h := setup(t, `{}`, true)
		h.db[sqlCourseOptions] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
		res := optionsFor(t, sdk.BuilderDataQuery{ID: "a", Source: src, Limit: 1000})["a"]
		if res.Error != "" || optionTitles(res.Items) != "Members=members/,Paid subscribers=paid/,Pro=tiers/pro" {
			t.Fatalf("%+v", res)
		}
	})
	t.Run("courses source answers no items while courses are off", func(t *testing.T) {
		setup(t, `{"courses_enabled":"off"}`, true)
		res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses", Limit: 1000})["c"]
		if res.Error != "" || len(res.Items) != 0 {
			t.Fatalf("%+v", res)
		}
	})
}
