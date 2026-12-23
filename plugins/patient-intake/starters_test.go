package main

import (
	"strconv"
	"strings"
	"testing"
)

// starterRowsFromContract reads the starter form rows of CONTRACT.md (section
// 19) into slug -> valid_months.
func starterRowsFromContract(t *testing.T) map[string]int {
	t.Helper()
	rows := map[string]int{}
	for _, line := range strings.Split(readFile(t, "CONTRACT.md"), "\n") {
		if !strings.HasPrefix(line, "| starter form `") {
			continue
		}
		rest := strings.TrimPrefix(line, "| starter form `")
		slug, rest, ok := strings.Cut(rest, "`")
		if !ok {
			t.Fatalf("contract row without a closing quote: %q", line)
		}
		_, after, ok := strings.Cut(rest, "`valid_months` ")
		if !ok {
			t.Fatalf("contract row %q has no valid_months", slug)
		}
		digits := after
		if i := strings.IndexFunc(after, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
			digits = after[:i]
		}
		n, err := strconv.Atoi(digits)
		if err != nil {
			t.Fatalf("contract row %q: valid_months %q", slug, digits)
		}
		rows[slug] = n
	}
	if len(rows) == 0 {
		t.Fatal("no starter form rows in CONTRACT.md")
	}
	return rows
}

func TestLoadStarters(t *testing.T) {
	forms, texts, err := loadStarters()
	if err != nil {
		t.Fatal(err)
	}
	want := starterRowsFromContract(t)
	if len(forms) != len(want) || len(forms) != 6 {
		t.Fatalf("%d starter forms, contract has %d, want 6", len(forms), len(want))
	}
	if len(texts) != 4 {
		t.Fatalf("%d consent texts, want 4", len(texts))
	}
	textKeys := map[string]bool{}
	for _, tx := range texts {
		textKeys[tx.Key] = true
		if !strings.Contains(tx.Body, "[") {
			t.Errorf("text %s has no blank", tx.Key)
		}
		if !strings.Contains(tx.Body, "have this checked by your indemnity provider or lawyer") {
			t.Errorf("text %s lacks the check line", tx.Key)
		}
		if !runesBetween(tx.Title, 1, 120) || !runesBetween(tx.Body, 1, 20000) {
			t.Errorf("text %s does not fit its columns", tx.Key)
		}
	}
	types := map[string]bool{}
	for _, f := range forms {
		months, ok := want[f.Slug]
		if !ok {
			t.Errorf("starter %q is not in the contract", f.Slug)
			continue
		}
		if f.ValidMonths != months {
			t.Errorf("%s: valid_months %d, contract %d", f.Slug, f.ValidMonths, months)
		}
		if f.ShortForm != (f.Slug != "referral") {
			t.Errorf("%s: short_form %v, want on for every starter but referral", f.Slug, f.ShortForm)
		}
		if msgs := validateDefinition(f.Definition, true, false); len(msgs) != 0 {
			t.Errorf("%s: %v", f.Slug, msgs)
		}
		for _, k := range consentKeys(f.Definition) {
			if !textKeys[k] {
				t.Errorf("%s: consent text %q is not shipped", f.Slug, k)
			}
		}
		for _, s := range f.Definition.Steps {
			for _, fl := range s.Fields {
				types[fl.Type] = true
			}
		}
		starterShape(t, f)
	}
	if len(types) != len(fieldTypes) {
		t.Errorf("starters use %d field types, want %d", len(types), len(fieldTypes))
	}
}

// starterShape checks what every starter shares: birth date on the first
// step, a consent step last with the required and the optional consents and a
// signature.
func starterShape(t *testing.T, f starterForm) {
	t.Helper()
	steps := f.Definition.Steps
	first := steps[0].Fields[0]
	if first.Key != "birth_date" || first.Type != typeDate || !first.Required {
		t.Errorf("%s: first question is %+v, want a required birth_date date", f.Slug, first)
	}
	last := steps[len(steps)-1]
	required, optional, signature := 0, 0, 0
	for _, fl := range last.Fields {
		switch {
		case fl.Type == typeConsent && fl.Required:
			required++
		case fl.Type == typeConsent:
			optional++
		case fl.Type == typeSignature:
			signature++
		}
	}
	if required != 2 || optional != 1 || signature != 1 {
		t.Errorf("%s: consent step has %d required, %d optional consents, %d signatures", f.Slug, required, optional, signature)
	}
}
