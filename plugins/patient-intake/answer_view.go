package main

import (
	"fmt"
	"slices"
	"strings"
)

// answerLine is one answer shown to a reader: the field label and the value.
type answerLine struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Flagged bool   `json:"flagged,omitempty"`
}

// stepView is one step of a response with its labelled answers.
type stepView struct {
	Title   string       `json:"title"`
	Answers []answerLine `json:"answers"`
}

// answerSteps turns the opened answers into labelled lines, steps in
// definition order. Consent and signature fields are left out (consents are
// shown from pti_consents), and so are empty answers.
func answerSteps(d definition, opened map[int]answers) []stepView {
	var out []stepView
	for i, st := range d.Steps {
		a, ok := opened[i+1]
		if !ok {
			continue
		}
		sv := stepView{Title: st.Title, Answers: []answerLine{}}
		for _, f := range st.Fields {
			if f.Type == typeConsent || f.Type == typeSignature || len(a[f.Key]) == 0 {
				continue
			}
			sv.Answers = append(sv.Answers, answerLine{
				Label:   f.Label,
				Value:   answerValue(f, a),
				Flagged: f.FlagIf != "" && slices.Contains(a[f.Key], f.FlagIf),
			})
		}
		out = append(out, sv)
	}
	return out
}

// answerValue is the readable value of field f in a.
func answerValue(f field, a answers) string {
	v := a[f.Key]
	switch f.Type {
	case typeMulti:
		return strings.Join(v, ", ")
	case typeYesNo:
		s := "No"
		if v[0] == "yes" {
			s = "Yes"
		}
		if more := a[f.Key+".more"]; len(more) > 0 {
			s += ": " + more[0]
		}
		return s
	}
	return v[0]
}

// birthDateOf is the first answer of the date field keyed birth_date, "" when
// there is none.
func birthDateOf(d definition, opened map[int]answers) string {
	for i, st := range d.Steps {
		_, birth := personFromAnswers(st, opened[i+1])
		if birth != "" {
			return birth
		}
	}
	return ""
}

// openSteps opens every saved step. A step that does not open or decode is
// counted in bad and logged by ids only, never by a value.
func openSteps(id int64, saved map[int]string) (opened map[int]answers, bad int) {
	opened = map[int]answers{}
	steps := make([]int, 0, len(saved))
	for n := range saved {
		steps = append(steps, n)
	}
	slices.Sort(steps)
	for _, n := range steps {
		plain, ok := openValue(responseStepContext(id, n), saved[n])
		var a answers
		var err error
		if ok {
			a, err = unmarshalAnswers([]byte(plain))
		}
		if !ok || err != nil {
			bad++
			logLine(fmt.Sprintf("open failed response=%d step=%d", id, n))
			continue
		}
		opened[n] = a
	}
	return opened, bad
}
