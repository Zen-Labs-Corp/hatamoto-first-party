package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func sampleDef() definition {
	return definition{Version: 1, Steps: []formStep{
		{Title: "About", Fields: []field{
			{Type: typeDate, Key: "birth_date", Label: "Birth date", Required: true},
			{Type: typeEmail, Key: "email", Label: "Email"},
			{Type: typeText, Key: "city", Label: "City"},
			{Type: typeNumber, Key: "age", Label: "Age"},
		}},
		{Title: "Details", Fields: []field{
			{Type: typeYesNo, Key: "smoke", Label: "Smoke", FlagIf: "yes", MoreOn: "yes"},
			{Type: typeChoice, Key: "pick", Label: "Pick", Options: []string{"a", "b"}, FlagIf: "b"},
			{Type: typeMulti, Key: "many", Label: "Many", Options: []string{"x", "y"}, FlagIf: "y"},
			{Type: typeScale, Key: "pain", Label: "Pain", Buckets: []string{"low", "high"}, FlagIf: "high"},
		}},
		{Title: "Guardian", GuardianOnly: true, Fields: []field{
			{Type: typeConsent, Key: "c1", Label: "Agree", Text: "terms"},
			{Type: typeConsent, Key: "c2", Label: "News", Text: consentNews},
			{Type: typeSignature, Key: "sig", Label: "Sign"},
		}},
	}}
}

func TestReadStepAnswersCapsAndOptions(t *testing.T) {
	d := sampleDef()
	v := url.Values{
		"a.city": {strings.Repeat("x", 201)},
	}
	if _, big := readStepAnswers(d.Steps[0], v); !big {
		t.Fatal("city over cap must be tooLong")
	}
	v = url.Values{"a.city": {strings.Repeat("é", 200)}, "a.age": {strings.Repeat("1", 21)}}
	if _, big := readStepAnswers(d.Steps[0], v); !big {
		t.Fatal("number over cap must be tooLong")
	}
	v = url.Values{"a.city": {"  Oslo  "}, "a.birth_date": {"nope"}}
	a, big := readStepAnswers(d.Steps[0], v)
	if big || a["city"][0] != "Oslo" || a["birth_date"][0] != "nope" {
		t.Fatalf("trim / keep date as typed: %v %v", a, big)
	}
	v = url.Values{
		"a.smoke": {"maybe"}, "m.smoke": {"two a day"}, "a.pick": {"zzz"},
		"a.many": {"x", "bad", "x", "y"}, "a.pain": {"high"},
	}
	a, big = readStepAnswers(d.Steps[1], v)
	if big {
		t.Fatal("unexpected tooLong")
	}
	if _, ok := a["smoke"]; ok {
		t.Fatal("unknown yes/no value kept")
	}
	if a["smoke.more"][0] != "two a day" {
		t.Fatalf("follow-up: %v", a)
	}
	if _, ok := a["pick"]; ok {
		t.Fatal("unknown option kept")
	}
	if len(a["many"]) != 2 || a["pain"][0] != "high" {
		t.Fatalf("multi/scale: %v", a)
	}
	a, _ = readStepAnswers(d.Steps[2], url.Values{"a.c1": {"on"}, "a.c2": {"yes"}})
	if _, ok := a["c1"]; ok || a["c2"][0] != "yes" {
		t.Fatalf("consent only yes: %v", a)
	}
}

func TestValidateStep(t *testing.T) {
	d := sampleDef()
	errs := validateStep(d.Steps[0], answers{"email": {"bad"}, "age": {"x1"}}, false)
	for _, k := range []string{"birth_date", "email", "age"} {
		if errs[k] == "" {
			t.Errorf("no error for %s", k)
		}
	}
	if errs["city"] != "" {
		t.Error("optional empty field has an error")
	}
	errs = validateStep(d.Steps[0], answers{"birth_date": {"2020-02-30"}}, false)
	if errs["birth_date"] == "" {
		t.Error("impossible date accepted")
	}
	errs = validateStep(d.Steps[0], answers{"birth_date": {"2020-02-29"}, "email": {"a@b.co"}, "age": {"12.5"}}, false)
	if len(errs) != 0 {
		t.Errorf("valid step has errors: %v", errs)
	}
	errs = validateStep(d.Steps[2], answers{}, true)
	if errs["c1"] == "" || errs["c2"] != "" || !strings.Contains(errs["sig"], "guardian") {
		t.Errorf("consent/news/signature: %v", errs)
	}
	for _, m := range errs {
		if strings.Contains(m, "bad") {
			t.Error("message echoes a value")
		}
	}
}

func TestFlagsOf(t *testing.T) {
	d := sampleDef()
	all := map[int]answers{2: {"smoke": {"yes"}, "pick": {"a"}, "many": {"x", "y"}, "pain": {"high"}}}
	if got := flagsOf(d, all); got != 3 {
		t.Fatalf("flags = %d", got)
	}
	if got := flagsOf(d, map[int]answers{}); got != 0 {
		t.Fatalf("flags = %d", got)
	}
}

func TestAgeOn(t *testing.T) {
	today := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		birth string
		age   int
		ok    bool
	}{
		{"2008-03-11", 17, true}, {"2008-03-10", 18, true}, {"2026-03-10", 0, true},
		{"2026-03-11", 0, false}, {"junk", 0, false},
	} {
		age, ok := ageOn(c.birth, today)
		if age != c.age || ok != c.ok {
			t.Errorf("ageOn(%q) = %d %v", c.birth, age, ok)
		}
	}
}

func TestVisibleSteps(t *testing.T) {
	d := sampleDef()
	if got := visibleSteps(d, false); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("self: %v", got)
	}
	if got := visibleSteps(d, true); len(got) != 3 || got[2] != 3 {
		t.Fatalf("guardian: %v", got)
	}
}

func TestAnswersJSONRoundTrip(t *testing.T) {
	in := answers{"many": {"x", "y"}, "city": {"Oslo"}}
	raw, err := marshalAnswers(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := unmarshalAnswers(raw)
	if err != nil || len(out["many"]) != 2 || out["city"][0] != "Oslo" {
		t.Fatalf("round trip: %v %v", out, err)
	}
	if _, err := unmarshalAnswers([]byte("{")); err == nil {
		t.Fatal("bad json accepted")
	}
}
