package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestIsReaderOwnerMakesNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	if ok, err := isReader(asOwner); !ok || err != nil {
		t.Errorf("isReader(owner) = %v, %v", ok, err)
	}
	if ok, _ := isReader(nil); ok {
		t.Error("nil user is a reader")
	}
	if ok, _ := isReader(&sdk.HTTPUser{ID: "u-v", Role: "viewer"}); ok {
		t.Error("a viewer is a reader")
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}

func TestIsReaderEditorAsksTheTable(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "true", nil }
	ok, err := isReader(asEditor)
	if !ok || err != nil {
		t.Fatalf("isReader(editor) = %v, %v", ok, err)
	}
	if len(h.calls) != 1 || h.calls[0].sql != sqlIsReader || len(h.calls[0].args) != 1 || h.calls[0].args[0] != "u-editor" {
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestReaderGate(t *testing.T) {
	h := newFakeHost(t)
	if res, ok := readerGate(nil); ok || res.Status != http.StatusForbidden || len(h.calls) != 0 {
		t.Errorf("nil user: %d ok=%v calls=%d", res.Status, ok, len(h.calls))
	}
	h.answer = func(call) (string, error) { return "false", nil }
	res, ok := readerGate(asEditor)
	if ok || res.Status != http.StatusForbidden || !strings.Contains(res.Body, `"ask":true`) {
		t.Errorf("non-reader: %d %s", res.Status, res.Body)
	}
	if _, ok := readerGate(asOwner); !ok {
		t.Error("the owner is refused")
	}
}

func TestAskReplyBody(t *testing.T) {
	res := askReply()
	if res.Status != http.StatusForbidden || !strings.Contains(res.Body, `"ask":true`) || !strings.Contains(res.Body, askText) {
		t.Errorf("askReply = %d %s", res.Status, res.Body)
	}
}
