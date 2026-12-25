package main

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	runCreatePages = "create_session_pages"
	maxFailReason  = 500
	maxShortField  = 120 // role, company, format, level, track
)

func init() { guest.OnRunStep(onStep) }

// onStep routes a run step. A panic fails the run with a plain reason. The
// fetch phase has nothing to read: the drafts route packed everything.
func onStep(st sdk.RunStep) (res sdk.RunStepResult, err error) {
	defer func() {
		if recover() != nil {
			res, err = failRun("The run stopped unexpectedly. Nothing was staged.")
		}
	}()
	switch st.Phase {
	case sdk.RunPhaseFetch:
		return sdk.RunStepResult{}, guest.RunFinish(callHost, nil)
	case sdk.RunPhaseTransform:
		info, ierr := guest.RunInfo(callHost)
		if ierr != nil {
			return failRun("The run inputs could not be read.")
		}
		if info.Name != runCreatePages {
			return failRun("Unknown run.")
		}
		return stagePages(info)
	}
	return sdk.RunStepResult{}, nil
}

// failRun fails the run with a one-line reason. The step itself then ends
// normally: an error returned from a step carries no reason the owner can read.
func failRun(reason string) (sdk.RunStepResult, error) {
	reason = strings.Join(strings.Fields(reason), " ")
	return sdk.RunStepResult{}, guest.RunFail(callHost, capBytes(reason, maxFailReason))
}

const badInputs = "The inputs were not made by the agenda page."

// stagePages checks the packed inputs and stages one speaker or session draft
// per item. Speakers are staged published (they go live when the owner
// publishes the changeset); sessions stay drafts until the owner sets day,
// room and time. Nothing here reads or writes plugin data or sends mail.
func stagePages(info sdk.RunInfo) (sdk.RunStepResult, error) {
	var p map[string]any
	_ = json.Unmarshal(info.Params, &p)
	step := paramString(p, "step")
	if step != "speakers" && step != "sessions" {
		return failRun("Choose the step: speakers or sessions.")
	}
	var raws []string
	for i := 1; i <= maxBatches; i++ {
		b := paramString(p, "batch_"+strconv.Itoa(i))
		if len(b) > maxBatchBytes {
			return failRun(badInputs)
		}
		if b != "" {
			raws = append(raws, b)
		}
	}
	var ups []sdk.EntityUpsert
	seen := map[int64]bool{}
	for _, b := range raws {
		var more []sdk.EntityUpsert
		var ok bool
		if step == "speakers" {
			more, ok = speakerUpserts(b, seen)
		} else {
			more, ok = sessionUpserts(b, seen)
		}
		if !ok {
			return failRun(badInputs)
		}
		ups = append(ups, more...)
	}
	s := loadSettings()
	if s.unread {
		return failRun("The settings could not be read. Nothing was staged.")
	}
	schema := s.SpeakerType
	if step == "sessions" {
		schema = s.SessionType
	}
	staged, already, owned := 0, 0, 0
	for _, up := range ups {
		up.Schema = schema
		res, err := guest.EntityUpsert(callHost, up)
		switch {
		case err != nil && guest.NotOwned(err):
			owned++
		case err != nil:
			return failRun("Some pages could not be staged. Try again.")
		case !res.Created:
			already++
		default:
			staged++
		}
	}
	return sdk.RunStepResult{}, guest.RunFinish(callHost, map[string]any{"staged": staged, "already": already, "owned": owned})
}

// paramString reads a run input as trimmed text.
func paramString(p map[string]any, key string) string {
	s, _ := p[key].(string)
	return strings.TrimSpace(s)
}

// decodeStrict decodes one batch: a JSON array whose objects have only the
// known keys.
func decodeStrict(raw string, out any) bool {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil {
		return false
	}
	return !dec.More() && bytes.Count([]byte(raw), []byte("{")) > 0
}

// runes reports whether s is at most n runes.
func runes(s string, n int) bool { return utf8.RuneCountInString(s) <= n }

// validLinks reports at most six http(s) links of at most 300 bytes.
func validLinks(links []string) bool {
	if len(links) > maxDraftLinks {
		return false
	}
	for _, l := range links {
		if !(strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")) || len(l) > maxLinkLen {
			return false
		}
	}
	return true
}

// idOK checks an item id once per run.
func idOK(id int64, seen map[int64]bool) bool {
	if id < 1 || id > maxProposalID || seen[id] {
		return false
	}
	seen[id] = true
	return true
}

// speakerUpserts turns one speakers batch into upserts; ok is false for any
// item that is not what the drafts route makes.
func speakerUpserts(raw string, seen map[int64]bool) (ups []sdk.EntityUpsert, ok bool) {
	var items []draftSpeaker
	if !decodeStrict(raw, &items) {
		return nil, false
	}
	for _, it := range items {
		it.Name = strings.TrimSpace(it.Name)
		if !idOK(it.ID, seen) || it.Name == "" || !runes(it.Name, maxName) || !runes(it.Role, maxShortField) ||
			!runes(it.Company, maxShortField) || !runes(it.Bio, maxBio) || !validLinks(it.Links) {
			return nil, false
		}
		key := "speaker-" + strconv.FormatInt(it.ID, 10)
		attrs := attrsOf(map[string]any{"role": it.Role, "company": it.Company, "bio": it.Bio, "source_uid": key})
		if len(it.Links) > 0 {
			attrs["links"] = it.Links
		}
		a, _ := json.Marshal(attrs)
		ups = append(ups, sdk.EntityUpsert{SourceKey: key, Name: it.Name, Attributes: a, Status: "published"})
	}
	return ups, true
}

// sessionUpserts turns one sessions batch into draft upserts.
func sessionUpserts(raw string, seen map[int64]bool) (ups []sdk.EntityUpsert, ok bool) {
	var items []draftSession
	if !decodeStrict(raw, &items) {
		return nil, false
	}
	for _, it := range items {
		it.Title = strings.TrimSpace(it.Title)
		if !idOK(it.ID, seen) || it.Title == "" || !runes(it.Title, maxTitle) || !runes(it.Abstract, maxAbstract) ||
			!runes(it.Format, maxShortField) || !runes(it.Level, maxShortField) || !runes(it.Track, maxShortField) ||
			len(it.Speakers) < 1 || len(it.Speakers) > 8 {
			return nil, false
		}
		for _, sp := range it.Speakers {
			if !entryIDRe.MatchString(sp) {
				return nil, false
			}
		}
		key := "session-" + strconv.FormatInt(it.ID, 10)
		attrs := attrsOf(map[string]any{"abstract": it.Abstract, "format": it.Format, "level": it.Level, "track": it.Track, "source_uid": key})
		attrs["speakers"] = it.Speakers
		attrs["kind"] = "session"
		a, _ := json.Marshal(attrs)
		ups = append(ups, sdk.EntityUpsert{SourceKey: key, Name: it.Title, Attributes: a, Status: "draft"})
	}
	return ups, true
}

// attrsOf drops the empty text values.
func attrsOf(m map[string]any) map[string]any {
	for k, v := range m {
		if s, isStr := v.(string); isStr && s == "" {
			delete(m, k)
		}
	}
	return m
}
