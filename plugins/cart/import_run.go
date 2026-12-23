package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// The import_products run turns one batch of an import into product entries
// in a changeset. The owner reviews and publishes it in core; the variants and
// stock follow from import_items (import_apply.go) once the entries exist. A
// run has no database in either phase, so everything it needs is in its inputs.

const (
	runImportProducts = "import_products"
	runCheckpointEach = 25
	runStepBudget     = 7 * time.Second // a step may run 10 s
	runSkipSlugsKept  = 10
	maxFailReason     = 500
)

func init() { guest.OnRunStep(onImportStep) }

// onImportStep routes a run step. Both phases end with run.finish or run.fail;
// a failure carries a fixed owner-readable reason, never host text or product data.
func onImportStep(st sdk.RunStep) (res sdk.RunStepResult, err error) {
	defer func() {
		if recover() != nil {
			res, err = failRun("The run stopped unexpectedly. Start the batch again from Shop, Products.")
		}
	}()
	switch st.Phase {
	case sdk.RunPhaseFetch:
		return sdk.RunStepResult{}, guest.RunFinish(callHost, nil)
	case sdk.RunPhaseTransform:
		info, err := guest.RunInfo(callHost)
		if err != nil {
			return failRun("The run inputs could not be read.")
		}
		if info.Name != runImportProducts {
			return failRun("This run is not known to the plugin.")
		}
		return importTransform(st, info)
	}
	return sdk.RunStepResult{}, nil
}

// failRun fails the run with a one-line reason. The step itself then ends
// normally: an error returned from a step carries no reason the owner can read.
func failRun(reason string) (sdk.RunStepResult, error) {
	reason = strings.Join(strings.Fields(reason), " ")
	if len(reason) > maxFailReason {
		reason = reason[:maxFailReason]
	}
	return sdk.RunStepResult{}, guest.RunFail(callHost, reason)
}

// runCursor is the progress kept between steps: the index of the next entry,
// how many entries were skipped and the first slugs of them. It is text of
// the form "idx", or "idx|skipped|slug,slug" once an entry was skipped.
type runCursor struct {
	next, skipped int
	slugs         []string
}

func parseRunCursor(s string) (runCursor, bool) {
	if s == "" {
		return runCursor{}, true
	}
	parts := strings.SplitN(s, "|", 3)
	var c runCursor
	var err error
	if c.next, err = strconv.Atoi(parts[0]); err != nil || c.next < 0 {
		return runCursor{}, false
	}
	if len(parts) == 3 {
		if c.skipped, err = strconv.Atoi(parts[1]); err != nil || c.skipped < 0 {
			return runCursor{}, false
		}
		if parts[2] != "" {
			c.slugs = strings.Split(parts[2], ",")
		}
	}
	return c, true
}

func (c runCursor) String() string {
	if c.skipped == 0 {
		return strconv.Itoa(c.next)
	}
	return strconv.Itoa(c.next) + "|" + strconv.Itoa(c.skipped) + "|" + strings.Join(c.slugs, ",")
}

func importTransform(st sdk.RunStep, info sdk.RunInfo) (sdk.RunStepResult, error) {
	var params map[string]string
	if json.Unmarshal(info.Params, &params) != nil {
		return failRun("The run inputs could not be read.")
	}
	p, err := decodeImportPayload(joinPayload(params))
	if err != nil {
		return failRun("The prepared batch is not valid. Start it again from Shop, Products.")
	}
	cur, ok := parseRunCursor(st.Cursor)
	if !ok || cur.next > len(p.E) {
		return failRun("The run lost its place. Start the batch again from Shop, Products.")
	}
	status := "published"
	if params["status"] == "draft" {
		status = "draft"
	}
	started := now()
	for cur.next < len(p.E) {
		e := p.E[cur.next]
		attrs, err := json.Marshal(e.A)
		if err != nil {
			return failRun("The prepared batch is not valid. Start it again from Shop, Products.")
		}
		_, err = guest.EntityUpsert(callHost, sdk.EntityUpsert{
			SourceKey: "product:" + e.S, Schema: schemaProduct, Slug: e.S, Name: e.N, Attributes: attrs, Status: status,
		})
		switch {
		case err == nil:
		case hostCode(err) == sdk.ErrInvalidArgument || hostCode(err) == sdk.ErrNotOwned:
			cur.skipped++
			if len(cur.slugs) < runSkipSlugsKept {
				cur.slugs = append(cur.slugs, e.S)
			}
		default:
			return failRun("Core could not stage the product pages. Try again.")
		}
		cur.next++
		if cur.next == len(p.E) {
			break
		}
		over := now().Sub(started) >= runStepBudget
		if over || cur.next%runCheckpointEach == 0 {
			_ = guest.RunProgress(callHost, cur.next, len(p.E), "Batch "+strconv.Itoa(p.B)+" of "+strconv.Itoa(p.N))
			if err := guest.RunCheckpoint(callHost, cur.String()); err != nil {
				return failRun("Core could not save the run's place. Try again.")
			}
			if over {
				return sdk.RunStepResult{}, nil // the host calls the next step
			}
		}
	}
	return sdk.RunStepResult{}, guest.RunFinish(callHost, importSummary(p, cur))
}

// importSummary is what the owner reads with the changeset.
func importSummary(p importPayload, c runCursor) map[string]any {
	staged := len(p.E) - c.skipped
	msg := "Batch " + strconv.Itoa(p.B) + " of " + strconv.Itoa(p.N) + ": " + strconv.Itoa(staged) + " products staged"
	if c.skipped > 0 {
		msg += ", " + strconv.Itoa(c.skipped) + " skipped (not yours: " + strings.Join(c.slugs, ", ")
		if c.skipped > len(c.slugs) {
			msg += ", and more"
		}
		msg += ")"
	}
	msg += ". Variants and stock follow once the changes are published."
	return map[string]any{"message": msg, "staged": staged, "skipped": c.skipped, "batch": p.B, "batches": p.N}
}
