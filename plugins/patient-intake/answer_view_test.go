package main

import (
	"reflect"
	"strings"
	"testing"
)

var viewDef = definition{Version: 1, Steps: []formStep{
	{Title: "About you", Fields: []field{
		{Type: typeText, Key: "city", Label: "City"},
		{Type: typeDate, Key: "birth_date", Label: "Birth date"},
		{Type: typeYesNo, Key: "meds", Label: "Taking medication?", MoreOn: "yes", FlagIf: "yes"},
	}},
	{Title: "More", Fields: []field{
		{Type: typeMulti, Key: "pets", Label: "Pets", Options: []string{"cat", "dog", "fish"}},
		{Type: typeConsent, Key: "ok", Label: "Agree", Text: "privacy"},
		{Type: typeSignature, Key: "sig", Label: "Signature"},
		{Type: typeText, Key: "empty", Label: "Empty"},
	}},
}}

var viewOpened = map[int]answers{
	1: {"city": {"Springfield"}, "birth_date": {"1988-03-04"}, "meds": {"yes"}, "meds.more": {"daily"}},
	2: {"pets": {"cat", "dog"}, "ok": {"on"}, "sig": {"Sam"}},
}

func TestAnswerSteps(t *testing.T) {
	got := answerSteps(viewDef, viewOpened)
	want := []stepView{
		{Title: "About you", Answers: []answerLine{
			{Label: "City", Value: "Springfield"},
			{Label: "Birth date", Value: "1988-03-04"},
			{Label: "Taking medication?", Value: "Yes: daily", Flagged: true},
		}},
		{Title: "More", Answers: []answerLine{{Label: "Pets", Value: "cat, dog"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answerSteps = %+v\nwant %+v", got, want)
	}
	if got := answerSteps(viewDef, map[int]answers{2: viewOpened[2]}); len(got) != 1 || got[0].Title != "More" {
		t.Errorf("a step that is not saved is listed: %+v", got)
	}
}

func TestBirthDateOf(t *testing.T) {
	if got := birthDateOf(viewDef, viewOpened); got != "1988-03-04" {
		t.Errorf("birthDateOf = %q", got)
	}
	if got := birthDateOf(viewDef, map[int]answers{2: viewOpened[2]}); got != "" {
		t.Errorf("birthDateOf without the step = %q", got)
	}
}

func TestOpenStepsCountsBadStepsWithoutValues(t *testing.T) {
	h := newFakeHost(t)
	good := fakeSealText(responseStepContext(7, 1), `{"city":["Springfield"]}`)
	other := fakeSealText(responseStepContext(8, 2), `{"secret":["Hidden Value"]}`) // sealed for another row
	h.seal.sealed = map[string][2]string{
		good:  {responseStepContext(7, 1), `{"city":["Springfield"]}`},
		other: {responseStepContext(8, 2), `{"secret":["Hidden Value"]}`},
	}
	opened, bad := openSteps(7, map[int]string{1: good, 2: other})
	if bad != 1 || len(opened) != 1 || opened[1]["city"][0] != "Springfield" {
		t.Fatalf("opened = %v, bad = %d", opened, bad)
	}
	if len(h.logs) != 1 || h.logs[0] != "open failed response=7 step=2" {
		t.Errorf("logs = %q", h.logs)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "Hidden") || strings.Contains(l, "Springfield") {
			t.Errorf("log line holds a value: %q", l)
		}
	}
}
