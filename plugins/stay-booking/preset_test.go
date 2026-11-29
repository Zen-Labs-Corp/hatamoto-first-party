package main

import (
	"regexp"
	"slices"
	"testing"
)

func TestPresetShapes(t *testing.T) {
	for code, p := range presets {
		if code == "off" {
			if len(p.Fields) != 0 {
				t.Error("off has fields")
			}
			continue
		}
		have := map[string]bool{}
		for _, f := range p.Fields {
			if have[f.Key] {
				t.Errorf("%s: duplicate key %s", code, f.Key)
			}
			have[f.Key] = true
		}
		for _, k := range p.CSV {
			if !have[k] {
				t.Errorf("%s: CSV key %s is not a field", code, k)
			}
		}
		if len(p.CSV) != len(p.Fields) {
			t.Errorf("%s: CSV lists %d of %d fields", code, len(p.CSV), len(p.Fields))
		}
		for _, f := range p.Fields {
			basic := slices.Contains([]string{"first_name", "surname", "nationality", "birth_date"}, f.Key)
			if basic == f.Sealed {
				t.Errorf("%s: %s sealed = %v, only the non-basic fields are sealed", code, f.Key, f.Sealed)
			}
			if f.Sealed && (f.Max == 0 || f.Max > 120) {
				t.Errorf("%s: sealed field %s has max %d", code, f.Key, f.Max)
			}
			if f.Type == "select" && len(f.Options) == 0 {
				t.Errorf("%s: select %s has no options", code, f.Key)
			}
		}
	}
}

func TestPresetCounts(t *testing.T) {
	es, ok := presetFor("es")
	if !ok || len(es.Fields) != 14 || len(es.sealedKeys()) != 10 {
		t.Errorf("es has %d fields, %d sealed", len(es.Fields), len(es.sealedKeys()))
	}
	if b, _ := presetFor("basic"); len(b.Fields) != 4 || len(b.sealedKeys()) != 0 {
		t.Errorf("basic = %+v", b.Fields)
	}
	for _, code := range []string{"it", "de", "pt"} {
		if p, ok := presetFor(code); !ok || len(p.sealedKeys()) == 0 {
			t.Errorf("%s: no sealed fields", code)
		}
	}
}

func TestPresetUnknown(t *testing.T) {
	for _, c := range []string{"fr", "", "ES"} {
		if _, ok := presetFor(c); ok {
			t.Errorf("preset %q exists", c)
		}
	}
}

func TestPresetGermanyForeignOnly(t *testing.T) {
	de, _ := presetFor("de")
	if got := len(de.fieldsFor("Germany", true)); got != 4 {
		t.Errorf("German national, foreign only: %d fields", got)
	}
	if got := len(de.fieldsFor("Germany", false)); got != len(de.Fields) {
		t.Errorf("German national, all guests: %d fields", got)
	}
	if got := len(de.fieldsFor("Sweden", true)); got != len(de.Fields) {
		t.Errorf("Swedish guest: %d fields", got)
	}
	es, _ := presetFor("es")
	if got := len(es.fieldsFor("Germany", true)); got != len(es.Fields) {
		t.Errorf("es must not skip for Germany: %d", got)
	}
}

func TestPresetKeysAvoidCardWords(t *testing.T) {
	bad := regexp.MustCompile(`(?i)card|cvc|cvv|pan|number|expiry`)
	for code, p := range presets {
		for _, f := range p.Fields {
			if bad.MatchString(f.Key) {
				t.Errorf("%s: key %s looks like a payment field", code, f.Key)
			}
		}
	}
}
