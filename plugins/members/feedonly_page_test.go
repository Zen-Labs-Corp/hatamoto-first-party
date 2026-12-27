package main

import (
	"errors"
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
)

func TestFeedOnlyRedirectsMemberPages(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"sign_in_enabled":false}`
	for _, path := range []string{"/subscribe", "/signin", "/welcome", "/account"} {
		out, err := redirectFilter(sdk.RedirectContext{Path: path, Cookies: map[string]string{"s": "x", "ref": "y"}})
		if err != nil || out.Redirect == nil || *out.Redirect != (sdk.Redirect{Status: 302, Location: "/"}) || len(out.SetCookies) != 0 {
			t.Errorf("%s: %+v err %v", path, out, err)
		}
	}
	out, _ := redirectFilter(sdk.RedirectContext{Path: "/enrol"})
	if out.Redirect != nil {
		t.Errorf("/enrol redirected: %+v", out.Redirect)
	}
}

func TestFeedOnlyRedirectFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	in := sdk.RedirectContext{Path: "/account"}
	for _, settings := range []string{`{}`, `{"sign_in_enabled":true}`} {
		h.settings = settings
		if out, _ := redirectFilter(in); !reflect.DeepEqual(out, in) {
			t.Errorf("%s: changed %+v", settings, out)
		}
	}
	h.settings = `{"sign_in_enabled":false}`
	h.hostErr[sdk.FnSettingsGet] = errors.New("down")
	if out, err := redirectFilter(in); err != nil || !reflect.DeepEqual(out, in) {
		t.Errorf("settings error: %+v %v", out, err)
	}
}

func TestFeedOnlyPageFilterLeavesPagesAlone(t *testing.T) {
	h, _ := site(t)
	h.settings = `{"sign_in_enabled":false}`
	cookies := map[string]string{sessionCookie: "tok", sentCookie: "a@b.c", "ref": "x"}
	query := map[string]string{"ref": "x", "from": "/account"}
	for _, path := range []string{"/signin", "/welcome", "/subscribe", "/account", "/enrol", "/directory", "/courses/x"} {
		in := pageAt(path, query, cookies)
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) || len(out.SetCookies) != 0 {
			t.Errorf("%s: changed %+v err %v", path, out, err)
		}
	}
}
