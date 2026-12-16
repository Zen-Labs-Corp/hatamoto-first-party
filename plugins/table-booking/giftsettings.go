package main

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The custom amount a guest can type, in whole currency units. A constant:
// the range has no setting.
const giftMinUnits, giftMaxUnits = 10, 500

const (
	giftMaxPresets   = 8
	giftPresetMax    = 99999 // whole units
	giftTermsRunes   = 2000
	giftDefaultValid = 60
	giftDefaultYears = 6
)

// giftSettings are the engine settings plus the gift card ones. Bad stored
// values fall back to their default.
type giftSettings struct {
	engineSettings
	ValidityMonths int
	// Presets are the amounts guests can pick, in minor units, ascending.
	Presets        []int64
	Prefix         string
	Terms          string
	RetentionYears int
}

// readGiftSettings reads the engine and gift card settings. A host error is
// returned, the caller decides whether to fail open or closed.
func readGiftSettings() (giftSettings, error) {
	eng, err := readEngineSettings()
	if err != nil {
		return giftSettings{}, err
	}
	var raw struct {
		Validity  *int    `json:"giftcard_validity_months"`
		Presets   *string `json:"giftcard_presets"`
		Prefix    string  `json:"giftcard_prefix"`
		Terms     string  `json:"giftcard_terms"`
		Retention *int    `json:"retention_giftcard_years"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return giftSettings{}, err
	}
	s := giftSettings{
		engineSettings: eng,
		ValidityMonths: clampInt(raw.Validity, 1, 120, giftDefaultValid),
		Prefix:         "GC",
		RetentionYears: clampInt(raw.Retention, 1, 20, giftDefaultYears),
	}
	presets := "25,50,100"
	if raw.Presets != nil {
		presets = *raw.Presets
	}
	s.Presets = parsePresets(presets, eng.Currency)
	if p := strings.ToUpper(strings.TrimSpace(raw.Prefix)); alnum(p) && len(p) <= 8 {
		s.Prefix = p
	}
	if t := strings.TrimSpace(raw.Terms); utf8.RuneCountInString(t) <= giftTermsRunes {
		s.Terms = t
	}
	return s, nil
}

// parsePresets reads "25,50,100" (whole units) into ascending, unique minor
// units; entries outside 1..99999 or not digits are dropped, at most eight stay.
func parsePresets(list, cur string) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, f := range strings.Split(list, ",") {
		f = strings.TrimSpace(f)
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil || len(f) > 6 || strings.Trim(f, "0123456789") != "" || n < 1 || n > giftPresetMax || seen[n] {
			continue
		}
		if len(out) == giftMaxPresets {
			break
		}
		seen[n] = true
		out = append(out, unitsToMinor(n, cur))
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// unitsToMinor turns whole currency units into minor units (JPY has none).
func unitsToMinor(units int64, currency string) int64 {
	for range currencyExp(currency) {
		units *= 10
	}
	return units
}

// customAmount parses an "other amount" a guest typed: digits only, whole
// units, from giftMinUnits to giftMaxUnits. It answers minor units.
func customAmount(raw, currency string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4 || strings.Trim(raw, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < giftMinUnits || n > giftMaxUnits {
		return 0, false
	}
	return unitsToMinor(n, currency), true
}
