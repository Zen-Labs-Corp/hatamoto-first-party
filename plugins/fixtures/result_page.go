package main

import "hatamoto.dev/sdk"

// The result page. A manager opens the emailed link, which lands on the site
// page /results?t=<token>; render.page fills the result_form section there (a
// plugin route's own HTML is sandboxed without forms).
//
// result_form content: screen "form" | "sent" | "done" | "closed" | "refused";
// message (a fixed line, never a query value); form: action, ft, manager, side,
// opponent, home, away, expires; done: home, away, score.

const (
	pathResults    = "/results"
	typeResultForm = "result_form"

	resultActionBase = "/p/fixtures/r/"
)

// stepMessages are the only texts the ?step= query can show.
var stepMessages = map[string]string{
	"reason":  "Say why the match did not go ahead.",
	"score":   "Scores go from 0 to 999.",
	"outcome": "Choose who won.",
	"check":   "Check the score and try again.",
	"off-dup": "This was already reported.",
}

// resultFormContent is the content of the result_form section, nil when the
// host is unavailable. It never prints a query value.
func resultFormContent(q map[string]string) map[string]any {
	c, refusal, unavailable := verifyToken(q["t"])
	if unavailable {
		return nil
	}
	if c == nil {
		return map[string]any{"screen": "refused", "message": refusal}
	}
	switch {
	case q["step"] == "sent":
		return map[string]any{"screen": "sent"}
	case c.lm.HasResult:
		return map[string]any{"screen": "done", "home": c.lm.Home, "away": c.lm.Away,
			"score": storedScore(c.lm.Result), "message": alreadySent}
	case c.lm.State != "scheduled":
		return map[string]any{"screen": "closed", "message": "This match is not waiting for a score. Ask the office if something is wrong."}
	}
	v := c.view("form")
	return map[string]any{
		"screen": "form", "action": resultActionBase + c.tok, "ft": v.FormToken, "manager": v.Manager,
		"side": v.Side, "opponent": v.Opponent, "home": v.Home, "away": v.Away, "expires": v.Expires,
		"message": stepMessages[q["step"]],
	}
}

// resultPageFilter fills the result_form section of /results?t=. It replaces
// the first results_list block (keeping id and title), else appends one. It
// fails open: a host error leaves the page as it was. p is not changed.
func resultPageFilter(p sdk.PageContext) sdk.PageContext {
	content := resultFormContent(p.Query)
	if content == nil {
		return p
	}
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Type == listPages[pathResults].section {
			blocks[i] = sdk.Block{ID: b.ID, Type: typeResultForm, Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typeResultForm, Content: content})
	return p
}
