package main

import (
	"strings"
	"testing"
)

func TestCourseEnrolCardSection(t *testing.T) {
	out := renderSection(t, "members_course_enrol", map[string]any{"course_key": "basics", "price": "€89.00", "lessons": 12, "can_enrol": true})
	for _, want := range []string{`class="hm-crs hm-crs-enrol"`, `hm-crs-price__amount">€89.00<`, `12 lessons`, `href="/enrol?course=basics"`, "Enrol now"} {
		if !strings.Contains(out, want) {
			t.Errorf("card lacks %q: %s", want, out)
		}
	}
	soon := renderSection(t, "members_course_enrol", map[string]any{"course_key": "basics", "price": "€89.00", "notice": "Enrolment opens soon."})
	if strings.Contains(soon, "/enrol?") || !strings.Contains(soon, `class="hm-crs-notice">Enrolment opens soon.</p>`) {
		t.Errorf("soon card: %s", soon)
	}
}

func enrolFormSample(extra map[string]any) map[string]any {
	c := map[string]any{"course_key": "basics", "title": "Basics", "lessons": 12, "price": "Free", "button": "Enrol", "can_enrol": true}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func TestCourseEnrolFormFree(t *testing.T) {
	out := renderSection(t, "members_course_enrol_form", enrolFormSample(map[string]any{"newsletter": true, "ask_name": true}))
	for _, want := range []string{`<form method="post" action="/p/members/enrol">`, `name="course" value="basics"`, `type="email" name="email" autocomplete="email" required`,
		`name="name"`, `name="newsletter"`, `>Enrol</button>`, `<ol class="hm-crs-steps"><li>Enrol</li><li>Start</li></ol>`, "12 lessons"} {
		if !strings.Contains(out, want) {
			t.Errorf("free form lacks %q: %s", want, out)
		}
	}
	for _, bad := range []string{`name="waiver"`, `name="csrf"`, `name="offer"`, "Promo codes", "checked"} {
		if strings.Contains(out, bad) {
			t.Errorf("free form has %q: %s", bad, out)
		}
	}
}

func TestCourseEnrolFormPaid(t *testing.T) {
	out := renderSection(t, "members_course_enrol_form", enrolFormSample(map[string]any{
		"paid": true, "price": "€89.00", "button": "Pay with Stripe", "waiver": true, "offer": "7", "tax_note": "VAT, worked out at checkout"}))
	for _, want := range []string{`name="waiver" value="1"`, `name="offer" value="7"`, "Promo codes go in on the next screen.", "VAT, worked out at checkout",
		`<li>Pay</li>`, `>Pay with Stripe</button>`, `hm-crs-waiver`} {
		if !strings.Contains(out, want) {
			t.Errorf("paid form lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "checked") {
		t.Errorf("waiver is pre-ticked: %s", out)
	}
}

func TestCourseEnrolFormSignedIn(t *testing.T) {
	out := renderSection(t, "members_course_enrol_form", enrolFormSample(map[string]any{"email": "ana@example.com", "csrf": "tok"}))
	if strings.Contains(out, `type="email"`) || !strings.Contains(out, "Enrolling as ana@example.com") || !strings.Contains(out, `name="csrf" value="tok"`) {
		t.Errorf("signed-in form: %s", out)
	}
}

func TestCourseEnrolFormNotEnrollable(t *testing.T) {
	out := renderSection(t, "members_course_enrol_form", map[string]any{"title": "Basics", "notice": "You're already enrolled.", "back": "/courses/basics"})
	if strings.Contains(out, "<form") || !strings.Contains(out, `class="hm-crs-notice">You&#39;re already enrolled.</p>`) || !strings.Contains(out, `href="/courses/basics"`) {
		t.Errorf("notice form: %s", out)
	}
}

func TestCourseEnrolSectionsEscape(t *testing.T) {
	c := enrolFormSample(map[string]any{"title": "<b>x</b>", "price": "<i>1</i>"})
	for _, typ := range []string{"members_course_enrol_form", "members_course_enrol"} {
		out := renderSection(t, typ, c)
		if strings.Contains(out, "<b>x") || strings.Contains(out, "<i>1") {
			t.Errorf("%s does not escape: %s", typ, out)
		}
	}
}

func TestCourseEnrolConfirmationSection(t *testing.T) {
	out := renderSection(t, "members_course_enrol", map[string]any{"enrolled": true, "title": "Basics", "start_url": "/courses/c1/a1", "start_label": "Start lesson 1"})
	for _, want := range []string{"You're enrolled in Basics.", `href="/courses/c1/a1"`, "Start lesson 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("card lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "hm-crs-price__amount\"") || strings.Contains(out, "Enrol now") {
		t.Errorf("price in confirmation: %s", out)
	}
}
