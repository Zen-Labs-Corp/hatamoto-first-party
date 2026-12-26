package main

import (
	"bytes"
	"html/template"
	"net/http"

	"hatamoto.dev/sdk"
)

// formView is everything the result page shows. Kind picks the block: "form",
// "sent", "done" (a result exists), "closed" (the match takes no score) or
// "refused".
type formView struct {
	Kind      string
	Token     string
	FormToken string
	Manager   string
	Side      string
	Opponent  string
	Home      string // names, home first, for the two score inputs
	Away      string
	Score     string // the stored score, for "done"
	Message   string // an error to show above the form
	Expires   string // weekday name
	// values kept after a refused post
	HomeScore, AwayScore, ScoreText, Outcome, Report, Reason string
	Off                                                      bool
}

var resultPageTmpl = template.Must(template.New("result").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{if eq .Kind "form"}}Send the score{{else}}Result{{end}}</title>
<style>
body{font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;margin:0;padding:1rem;line-height:1.5;color:#1a1a1a;background:#fff}
main{max-width:28rem;margin:0 auto}
h1{font-size:1.5rem;margin:.5rem 0 1rem}
label{display:block;margin:.75rem 0 .25rem}
input[type=text],input[type=number]{box-sizing:border-box;width:100%;min-height:44px;padding:.5rem;font:inherit;border:1px solid #767676;border-radius:4px}
.scores{display:flex;gap:1rem}.scores div{flex:1}
fieldset{border:0;padding:0;margin:.75rem 0}
.choice{display:flex;align-items:center;gap:.5rem;min-height:44px;margin:0}
.choice input{width:1.5rem;height:1.5rem}
button{min-height:44px;padding:.5rem 1.25rem;margin-top:1rem;font:inherit;border:0;border-radius:4px;background:#1a1a1a;color:#fff}
.err{padding:.75rem;border:2px solid #b00020;border-radius:4px}
.small{color:#555;font-size:.9rem;margin-top:1.5rem}
</style></head><body><main>
{{if eq .Kind "form"}}
<h1>Send the score</h1>
<p>Hi {{if .Manager}}{{.Manager}}{{else}}there{{end}}, how did {{.Side}} get on against {{.Opponent}}?</p>
{{if .Message}}<p class="err" role="alert">{{.Message}}</p>{{end}}
<form method="post" action="/p/fixtures/r/{{.Token}}">
<input type="hidden" name="ft" value="{{.FormToken}}">
<div class="scores">
<div><label for="home">{{.Home}}</label><input id="home" name="home" type="number" inputmode="numeric" min="0" max="999" value="{{.HomeScore}}"></div>
<div><label for="away">{{.Away}}</label><input id="away" name="away" type="number" inputmode="numeric" min="0" max="999" value="{{.AwayScore}}"></div>
</div>
<label for="score_text">Or the score as text</label>
<input id="score_text" name="score_text" type="text" maxlength="40" value="{{.ScoreText}}">
<fieldset><legend>Who won?</legend>
<label class="choice"><input type="radio" name="outcome" value="ours"{{if eq .Outcome "ours"}} checked{{end}}> We won</label>
<label class="choice"><input type="radio" name="outcome" value="draw"{{if eq .Outcome "draw"}} checked{{end}}> Draw</label>
<label class="choice"><input type="radio" name="outcome" value="theirs"{{if eq .Outcome "theirs"}} checked{{end}}> They won</label>
</fieldset>
<label for="report">One line for the website (optional)</label>
<input id="report" name="report" type="text" maxlength="120" value="{{.Report}}">
<label class="choice"><input type="checkbox" name="off" value="1"{{if .Off}} checked{{end}}> Match did not go ahead</label>
<label for="reason">Why not?</label>
<input id="reason" name="reason" type="text" maxlength="200" value="{{.Reason}}">
<button type="submit">Send result</button>
</form>
<p class="small">This link works for this match only and expires on {{.Expires}}. The office can correct a score.</p>
{{else if eq .Kind "sent"}}
<h1>Thanks</h1>
<p>Got it. The office has your answer.</p>
{{else if eq .Kind "done"}}
<h1>Result</h1>
<p>{{.Home}} v {{.Away}}{{if .Score}}: {{.Score}}{{end}}</p>
<p>{{.Message}}</p>
{{else}}
<h1>Result</h1>
<p>{{.Message}}</p>
{{end}}
</main></body></html>
`))

// htmlPage renders the page with the headers every answer carries.
func htmlPage(status int, v formView) sdk.HTTPResponse {
	var b bytes.Buffer
	if err := resultPageTmpl.Execute(&b, v); err != nil {
		return sdk.HTTPResponse{Status: http.StatusInternalServerError, Headers: pageHeaders(), Body: "Something went wrong."}
	}
	return sdk.HTTPResponse{Status: status, Headers: pageHeaders(), Body: b.String()}
}

func pageHeaders() map[string]string {
	return map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"}
}

func messagePage(status int, msg string) sdk.HTTPResponse {
	return htmlPage(status, formView{Kind: "refused", Message: msg})
}
