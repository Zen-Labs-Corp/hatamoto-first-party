package main

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
)

func geoArgs(v string) []jsontext.Value { return []jsontext.Value{jsontext.Value(v)} }

func TestGeoFuncExact(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"lat":51.501234,"lng":-0.124567,"p":"exact","s":"for_sale"}`, nil
	}
	got, err := geoFunc(geoArgs(`"e1"`))
	if err != nil || got != "51.50123,-0.12457,0" {
		t.Fatalf("geo = %q, %v", got, err)
	}
	if n := len(h.dbCalls()); n != 1 {
		t.Errorf("%d db calls, want 1", n)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
}

func TestGeoFuncAreaHidesStoredPoint(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"lat":51.501234,"lng":-0.124567,"p":"area","s":"for_sale"}`, nil
	}
	got, err := geoFunc(geoArgs(`"e1"`))
	if err != nil || got == "" {
		t.Fatalf("geo = %q, %v", got, err)
	}
	if strings.Contains(got, "51.5012") || strings.Contains(got, "0.1245") || !strings.HasSuffix(got, ",500") {
		t.Errorf("geo = %q leaks the stored point or has the wrong radius", got)
	}
}

func TestGeoFuncEmptyCases(t *testing.T) {
	h := newFakeHost(t)
	cells := map[string]string{
		"hidden":   `{"lat":51.5,"lng":-0.1,"p":"exact","s":"withdrawn"}`,
		"nopoint":  `{"lat":null,"lng":null,"p":"area","s":"for_sale"}`,
		"halfpair": `{"lat":51.5,"lng":null,"p":"area","s":"for_sale"}`,
		"garbage":  `"x"`,
	}
	for name, cell := range cells {
		h.answer = func(c call) (string, error) { return cell, nil }
		if got, err := geoFunc(geoArgs(`"e1"`)); got != "" || err != nil {
			t.Errorf("%s: geo = %q, %v", name, got, err)
		}
	}
	h.answer = func(c call) (string, error) { return "", errors.New("boom") }
	if got, err := geoFunc(geoArgs(`"e1"`)); got != "" || err != nil {
		t.Errorf("host error: geo = %q, %v", got, err)
	}
}

func TestGeoFuncNoRow(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "null", nil }
	if got, err := geoFunc(geoArgs(`"e1"`)); got != "" || err != nil {
		t.Errorf("geo = %q, %v", got, err)
	}
}

func TestGeoFuncBadArgsMakeNoCall(t *testing.T) {
	h := newFakeHost(t)
	for _, args := range [][]jsontext.Value{
		nil, geoArgs(`5`), geoArgs(`""`), geoArgs(`{"id":"e1"}`), geoArgs(`"` + strings.Repeat("a", 65) + `"`),
		{jsontext.Value(`"a"`), jsontext.Value(`"b"`)},
	} {
		if got, err := geoFunc(args); got != "" || err != nil {
			t.Errorf("args %v: geo = %q, %v", args, got, err)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.logs) != 0 {
		t.Errorf("bad args made host calls: %v", h.dbCalls())
	}
}
