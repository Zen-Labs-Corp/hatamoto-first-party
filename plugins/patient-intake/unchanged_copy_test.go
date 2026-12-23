package main

import (
	"reflect"
	"testing"
)

func TestCarryAnswers(t *testing.T) {
	oldSt := formStep{Fields: []field{
		{Type: typeText, Key: "city"}, {Type: typeText, Key: "age"}, {Type: typeConsent, Key: "agree"},
		{Type: typeSignature, Key: "sig"}, {Type: typeYesNo, Key: "pain"}, {Type: typeChoice, Key: "plan", Options: []string{"a", "b"}},
		{Type: typeText, Key: "gone"},
	}}
	st := formStep{Fields: []field{
		{Type: typeText, Key: "city"}, {Type: typeChoice, Key: "age", Options: []string{"x"}}, {Type: typeConsent, Key: "agree"},
		{Type: typeSignature, Key: "sig"}, {Type: typeYesNo, Key: "pain"}, {Type: typeChoice, Key: "plan", Options: []string{"b", "c"}},
		{Type: typeText, Key: "new"},
	}}
	old := answers{
		"city": {"Oslo"}, "age": {"x"}, "agree": {"yes"}, "sig": {"Jane Smith"},
		"pain": {"yes"}, "pain.more": {"left knee"}, "plan": {"a"}, "gone": {"v"},
	}
	want := answers{"city": {"Oslo"}, "pain": {"yes"}, "pain.more": {"left knee"}}
	if got := carryAnswers(st, oldSt, old); !reflect.DeepEqual(got, want) {
		t.Errorf("carried %v, want %v", got, want)
	}
	if got := carryAnswers(st, oldSt, answers{}); len(got) != 0 {
		t.Errorf("carried %v from nothing", got)
	}
}
