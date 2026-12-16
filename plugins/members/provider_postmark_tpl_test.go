package main

import (
	"strings"
	"testing"
	"time"
)

var tplBody = sharedBody{Subject: "S", HTML: "<p>{{k}}</p>", Text: "{{k}}"}

func tplSetup(t *testing.T) (*nlHost, *pmFake, postmark) {
	t.Helper()
	h := useNLHost(t)
	clock := time.Time(clock0)
	useClock(t, clock0)
	f := newPMFake(&clock)
	h.answer = f.answer
	return h, f, postmark{pmSettings()}
}

func TestPostmarkShareCreatesOnceAndCaches(t *testing.T) {
	h, f, p := tplSetup(t)
	alias, ok := p.share(7, "full", tplBody, testBudget(t))
	if !ok || !strings.HasPrefix(alias, "hm-nl-7-full-") || len(alias) != len("hm-nl-7-full-")+16 {
		t.Fatalf("alias %q ok=%v", alias, ok)
	}
	if len(h.reqs) != 2 || h.reqs[0].Method != "GET" || h.reqs[1].Method != "POST" {
		t.Fatalf("requests %+v", h.reqs)
	}
	if f.templates[alias]["HtmlBody"] != "<p>{{k}}</p>" || f.templates[alias]["Subject"] != "S" {
		t.Fatalf("stored %v", f.templates[alias])
	}
	if h.kv[pmTplKey(7, alias)] != "ok" {
		t.Fatalf("kv %v", h.kv)
	}
	h.reqs = nil
	if a2, ok := p.share(7, "full", tplBody, testBudget(t)); !ok || a2 != alias || len(h.reqs) != 0 {
		t.Fatalf("second share: %q %v %d requests", a2, ok, len(h.reqs))
	}
	other := tplBody
	other.HTML = "<p>x{{k}}</p>"
	if pmAlias(7, "full", other) == alias || pmAlias(7, "full", tplBody) != alias {
		t.Fatal("alias is not a stable hash of the body")
	}
}

func TestPostmarkShareFindsAnExistingTemplate(t *testing.T) {
	h, f, p := tplSetup(t)
	alias := pmAlias(7, "full", tplBody)
	f.templates[alias] = map[string]string{}
	if a, ok := p.share(7, "full", tplBody, testBudget(t)); !ok || a != alias {
		t.Fatal("existing template not reused")
	}
	if len(h.reqs) != 1 || h.reqs[0].Method != "GET" {
		t.Fatalf("requests %+v", h.reqs)
	}
}

func TestPostmarkShareRefusedIsCached(t *testing.T) {
	h, f, p := tplSetup(t)
	f.refuseTemplates = true
	if _, ok := p.share(7, "full", tplBody, testBudget(t)); ok {
		t.Fatal("refused template reported ok")
	}
	n := len(h.reqs)
	if _, ok := p.share(7, "full", tplBody, testBudget(t)); ok || len(h.reqs) != n {
		t.Fatalf("a refusal is retried: %d requests", len(h.reqs)-n)
	}
	if h.kv[pmTplKey(7, pmAlias(7, "full", tplBody))] != "no" {
		t.Fatalf("kv %v", h.kv)
	}
}

func TestPostmarkShareServerErrorIsRetried(t *testing.T) {
	h, f, p := tplSetup(t)
	down := true
	h.answer = func(r fetchReq) fetchResp {
		if down {
			return fetchResp{Status: 503, Body: "{}"}
		}
		return f.answer(r)
	}
	if _, ok := p.share(7, "full", tplBody, testBudget(t)); ok {
		t.Fatal("503 reported ok")
	}
	down = false
	if _, ok := p.share(7, "full", tplBody, testBudget(t)); !ok {
		t.Fatal("not retried after a 503")
	}
}

func TestPostmarkCleanup(t *testing.T) {
	h, f, p := tplSetup(t)
	done, live := pmAlias(1, "full", tplBody), pmAlias(2, "full", tplBody)
	f.templates[done], f.templates[live] = map[string]string{}, map[string]string{}
	h.kv[pmTplKey(1, done)], h.kv[pmTplKey(2, live)] = "ok", "ok"
	h.kv[pmTplKey(1, "hm-nl-1-teaser-0000000000000000")] = "no"
	seen := interceptDB(t, sqlRule{"jsonb_array_elements_text", func(args []any) (string, int64, error) {
		return "[1]", 1, nil
	}})
	p.cleanup(testBudget(t))
	if _, ok := f.templates[done]; ok {
		t.Fatal("template of a done issue kept")
	}
	if _, ok := f.templates[live]; !ok {
		t.Fatal("template of a sending issue deleted")
	}
	if len(h.kv) != 1 || h.kv[pmTplKey(2, live)] != "ok" {
		t.Fatalf("kv %v", h.kv)
	}
	if len(*seen) != 1 || !strings.Contains((*seen)[0].sql, "'done', 'stopped', 'cancelled'") {
		t.Fatalf("sql %+v", *seen)
	}
}

func TestPostmarkCleanupWithNothingStoredDoesNothing(t *testing.T) {
	h, _, p := tplSetup(t)
	seen := interceptDB(t, sqlRule{"issues", okCell("[]")})
	p.cleanup(testBudget(t))
	if len(*seen) != 0 || len(h.reqs) != 0 {
		t.Fatalf("%d sql, %d requests", len(*seen), len(h.reqs))
	}
}
