package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPrintPageEscapesValues(t *testing.T) {
	res := printPage(printView{ID: 1, Name: "<script>alert(1)</script>", Steps: []stepView{{Title: "S", Answers: []answerLine{{Label: "L", Value: `"><img src=x>`}}}}})
	if res.Status != http.StatusOK || strings.Contains(res.Body, "<script>") || strings.Contains(res.Body, "<img") {
		t.Errorf("unescaped output: %s", res.Body)
	}
	if !strings.Contains(res.Body, "&lt;script&gt;") {
		t.Error("the name is not shown escaped")
	}
}

func TestPrintRefusesNobodyBeforeAnyHostCall(t *testing.T) {
	h := newFakeHost(t)
	res, _ := serve(responseRequest(http.MethodGet, "/admin/responses/{id}/print", nil))
	if res.Status != http.StatusForbidden || len(h.calls) != 0 {
		t.Errorf("print = %d with %d host calls", res.Status, len(h.calls))
	}
}

func TestBirthAndConsentsText(t *testing.T) {
	if birthText("1988-03-04") != "04/03/1988" || birthText("") != "" {
		t.Error("birthText")
	}
	at := time.Date(2027, 1, 9, 19, 42, 0, 0, time.UTC)
	got := consentsText([]consentView{{Title: "Treatment", Version: 3, TypedName: "Sam", SignedAt: at}, {Title: "Privacy", Version: 2}}, time.UTC)
	if got != `Treatment v3, Privacy v2 · typed "Sam" 9 Jan 19:42` {
		t.Errorf("consentsText = %q", got)
	}
}
