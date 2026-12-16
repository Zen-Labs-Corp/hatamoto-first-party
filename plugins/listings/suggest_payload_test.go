package main

import (
	"reflect"
	"strings"
	"testing"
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
		"unknown key":  `{"k":"edit","id":1,"e":"` + probeEntity + `","f":{"phone":"1"},"x":1}`,
		"bad kind":     `{"k":"delete","id":1,"e":"` + probeEntity + `","f":{"phone":"1"}}`,
		"id zero":      `{"k":"edit","id":0,"e":"` + probeEntity + `","f":{"phone":"1"}}`,
		"edit no uuid": `{"k":"edit","id":1,"e":"abc","f":{"phone":"1"}}`,
		"new no name":  `{"k":"new","id":1,"f":{"phone":"1"}}`,
		"empty fields": `{"k":"edit","id":1,"e":"` + probeEntity + `","f":{}}`,
		"not json":     `nope`,
		"trailing":     `{"k":"new","id":1,"n":"x","f":{"a":1}} {}`,
		"over 4096":    `{"k":"new","id":1,"n":"x","f":{"a":"` + strings.Repeat("x", 4100) + `"}}`,
	} {
		if _, err := decodePayload(raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
