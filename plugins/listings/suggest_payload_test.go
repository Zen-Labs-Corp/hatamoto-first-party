package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPayloadRoundTrip(t *testing.T) {
	in := stagePayload{K: "edit", ID: 7, E: probeEntity, F: map[string]any{"phone": "01234 567890"}}
	raw, ok := encodePayload(in)
	if !ok {
		t.Fatal("encode refused")
	}
	got, err := decodePayload(raw)
	if err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("got %+v, %v", got, err)
	}
	newer := stagePayload{K: "new", ID: 3, N: "Corran & Daughters", F: map[string]any{"postcode": "AB1 2CD"}}
	raw, _ = encodePayload(newer)
	if got, err := decodePayload(raw); err != nil || !reflect.DeepEqual(got, newer) {
		t.Fatalf("new: got %+v, %v", got, err)
	}
	if _, ok := encodePayload(stagePayload{K: "new", ID: 1, N: "x", F: map[string]any{"a": strings.Repeat("x", 5000)}}); ok {
		t.Error("an oversized payload was encoded")
	}
}

func TestDecodePayloadRefuses(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown key":         `{"k":"edit","id":1,"e":"` + probeEntity + `","f":{"phone":"1"},"x":1}`,
		"bad kind":            `{"k":"delete","id":1,"e":"` + probeEntity + `","f":{"phone":"1"}}`,
		"id zero":             `{"k":"edit","id":0,"e":"` + probeEntity + `","f":{"phone":"1"}}`,
		"edit no uuid":        `{"k":"edit","id":1,"e":"abc","f":{"phone":"1"}}`,
		"new no name":         `{"k":"new","id":1,"f":{"phone":"1"}}`,
		"empty fields":        `{"k":"edit","id":1,"e":"` + probeEntity + `","f":{}}`,
		"not json":            `nope`,
		"trailing":            `{"k":"new","id":1,"n":"x","f":{"a":1}} {}`,
		"over 16384":          `{"k":"new","id":1,"n":"x","f":{"a":"` + strings.Repeat("x", 16400) + `"}}`,
		"post no name":        `{"k":"post","id":1,"f":{"a":1}}`,
		"post_edit no source": `{"k":"post_edit","id":1,"e":"` + probeEntity + `","f":{"a":1}}`,
	} {
		if _, err := decodePayload(raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPayloadPartsRoundTripKeepsRunes(t *testing.T) {
	desc := strings.Repeat("Café ünïcode — 日本語 <b>&</b> ", 300) // about 11 KB
	in := stagePayload{K: "post", ID: 12, N: "Night Baker", F: map[string]any{"body": desc, "status": "open"}}
	parts, ok := encodePayloadParts(in)
	if !ok || len(parts) != 3 {
		t.Fatalf("ok %v, %d parts", ok, len(parts))
	}
	for i, p := range parts {
		if len(p) > maxPayloadBytes || !utf8.ValidString(p) {
			t.Errorf("part %d: %d bytes, valid %v", i, len(p), utf8.ValidString(p))
		}
	}
	got, err := decodePayload(strings.Join(parts, ""))
	if err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("round trip: %v", err)
	}
	if _, ok := encodePayloadParts(stagePayload{K: "post", ID: 1, N: "x", F: map[string]any{"a": strings.Repeat("é", 9000)}}); ok {
		t.Error("a payload over four parts was accepted")
	}
	small, ok := encodePayloadParts(stagePayload{K: "post_edit", ID: 1, E: probeEntity, O: 4, F: map[string]any{"a": 1}})
	if !ok || len(small) != 1 {
		t.Errorf("small payload: %v %v", small, ok)
	}
}
