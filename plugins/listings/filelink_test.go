package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// linkHost answers forms.file_link with reply and records the arguments.
func linkHost(t *testing.T, reply sdk.FormsFileLink, err error) *[]sdk.FormsFileLinkArgs {
	t.Helper()
	var got []sdk.FormsFileLinkArgs
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsFileLink {
			return inner(fn, args, out)
		}
		a, ok := args.(sdk.FormsFileLinkArgs)
		if !ok {
			t.Fatalf("args = %T", args)
		}
		got = append(got, a)
		if err != nil {
			return err
		}
		*(out.(*sdk.FormsFileLink)) = reply
		return nil
	}
	return &got
}

func TestMintFileLinkArgsAndAbsoluteURL(t *testing.T) {
	got := linkHost(t, sdk.FormsFileLink{URL: "/-/ff/tok123", ExpiresAt: "2026-01-09T10:00:00Z"}, nil)
	l, err := mintFileLink("sub-1", "cv", "https://site.example")
	if err != nil {
		t.Fatal(err)
	}
	if want := []sdk.FormsFileLinkArgs{{SubmissionID: "sub-1", Field: "cv", TTLSeconds: 604800}}; !reflect.DeepEqual(*got, want) {
		t.Errorf("args = %+v", *got)
	}
	if l.URL != "https://site.example/-/ff/tok123" || !l.Expires.Equal(time.Date(2026, 1, 9, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("link = %+v", l)
	}
	if l, err := mintFileLink("sub-1", "cv", ""); err != nil || l.URL != "/-/ff/tok123" {
		t.Errorf("no origin: %+v, %v", l, err)
	}
}

func TestMintFileLinkTTLSendsTheGivenLife(t *testing.T) {
	got := linkHost(t, sdk.FormsFileLink{URL: "/-/ff/tok123", ExpiresAt: "2026-01-09T10:00:00Z"}, nil)
	if _, err := mintFileLinkTTL("sub-1", "cv", "", dashFileLinkTTL); err != nil {
		t.Fatal(err)
	}
	if want := []sdk.FormsFileLinkArgs{{SubmissionID: "sub-1", Field: "cv", TTLSeconds: 600}}; !reflect.DeepEqual(*got, want) {
		t.Errorf("args = %+v, want %+v", *got, want)
	}
}

func TestMintFileLinkAbsoluteStaysAbsolute(t *testing.T) {
	linkHost(t, sdk.FormsFileLink{URL: "https://site.example/-/ff/tok", ExpiresAt: "2026-01-09T10:00:00Z"}, nil)
	l, err := mintFileLink("s", "cv", "https://other.example")
	if err != nil || l.URL != "https://site.example/-/ff/tok" {
		t.Errorf("link = %+v, %v", l, err)
	}
}

func TestMintFileLinkRefusesOtherURLs(t *testing.T) {
	for _, u := range []string{"", "/other/tok", "/-/ff/", "//evil.example/-/ff/x", "https://site.example/media/x", "javascript:alert(1)", "https://u:p@site.example/-/ff/x", "ftp://site.example/-/ff/x"} {
		linkHost(t, sdk.FormsFileLink{URL: u, ExpiresAt: "2026-01-09T10:00:00Z"}, nil)
		if _, err := mintFileLink("s", "cv", "https://site.example"); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
	linkHost(t, sdk.FormsFileLink{URL: "/-/ff/x", ExpiresAt: "tomorrow"}, nil)
	if _, err := mintFileLink("s", "cv", ""); err == nil {
		t.Error("bad expiry accepted")
	}
}

func TestMintFileLinkSurfacesHostError(t *testing.T) {
	linkHost(t, sdk.FormsFileLink{}, &sdk.HostError{Code: sdk.ErrRateLimited})
	_, err := mintFileLink("s", "cv", "")
	if !hostCode(err, sdk.ErrRateLimited) {
		t.Errorf("err = %v", err)
	}
}

func TestLinkPath(t *testing.T) {
	for in, want := range map[string]string{
		"/-/ff/tok":                       "/-/ff/tok",
		"https://site.example/-/ff/tok":   "/-/ff/tok",
		"https://site.example/-/ff/t?x=1": "/-/ff/t?x=1",
		"https://site.example/other":      "",
		"/-/ffx/tok":                      "",
		"":                                "",
	} {
		if got := linkPath(in); got != want {
			t.Errorf("linkPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFileAnswers(t *testing.T) {
	fields := map[string]any{
		"name": "Ann", "note": map[string]any{"name": "x.pdf"},
		"photo": map[string]any{"id": "f2", "name": "p.png", "size": 2500000.0, "type": "image/png"},
		"cv":    map[string]any{"id": "f1", "name": "cv.pdf", "size": 412000.0, "type": "application/pdf"},
		"many":  []any{map[string]any{"id": "f3"}},
		"Bad":   map[string]any{"id": "f4"},
		"empty": map[string]any{"id": ""},
		"zeta":  map[string]any{"id": "f5"},
	}
	got := fileAnswers(fields, 3)
	var keys []string
	for _, a := range got {
		keys = append(keys, a.Field)
	}
	if strings.Join(keys, ",") != "cv,photo,zeta" {
		t.Fatalf("keys = %v", keys)
	}
	if got[0].Type != "application/pdf" || got[0].Size != 412000 {
		t.Errorf("cv = %+v", got[0])
	}
	if n := len(fileAnswers(fields, 2)); n != 2 {
		t.Errorf("cap gave %d", n)
	}
}

func TestFileTexts(t *testing.T) {
	for n, want := range map[int64]string{0: "", 500: "500 B", 412000: "402 KB", 2500000: "2.4 MB"} {
		if got := fileSizeText(n); got != want {
			t.Errorf("fileSizeText(%d) = %q, want %q", n, got, want)
		}
	}
	if fileKind("application/pdf") != "PDF" || fileKind("application/msword") != "Word" || fileKind("image/png") != "file" {
		t.Error("fileKind")
	}
}
