package main

import (
	"net/http"
	"reflect"
	"testing"
)

func TestPGConsentVersions(t *testing.T) {
	e := openPG(t)
	code, body := adminGet(t, "/admin/consent-texts", asOwner)
	if code != http.StatusOK {
		t.Fatalf("GET = %d %v", code, body)
	}
	if texts, _ := body["texts"].([]any); len(texts) != 4 {
		t.Fatalf("%d texts after seeding, want 4", len(texts))
	}
	for i, title := range []string{"Second wording", "Third wording"} {
		code, body := adminSend(t, http.MethodPost, "/admin/consent-texts", "", asOwner,
			`{"key":"privacy","title":"`+title+`","body":"Body `+title+`"}`)
		if code != http.StatusCreated || body["version"] != float64(i+2) {
			t.Fatalf("POST %d = %d %v", i+1, code, body)
		}
	}
	res, err := serve(httpGet("/admin/consent-texts", asOwner, map[string][]string{"key": {"privacy"}}))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("GET key = %v %v", res.Status, err)
	}
	var got struct {
		Versions []struct {
			Version int
			Title   string
			Body    string
		}
	}
	if err := jsonInto(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	var versions []int
	for _, v := range got.Versions {
		versions = append(versions, v.Version)
	}
	if !reflect.DeepEqual(versions, []int{3, 2, 1}) {
		t.Fatalf("versions %v, want [3 2 1]", versions)
	}
	if got.Versions[0].Body != "Body Third wording" || got.Versions[1].Body != "Body Second wording" || got.Versions[2].Body == "" {
		t.Errorf("bodies %+v", got.Versions)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consent_texts WHERE key = 'privacy'`); n != 3 {
		t.Errorf("%d privacy rows, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consent_texts WHERE key = 'privacy' AND version = 1 AND "by" = ''`); n != 1 {
		t.Error("version 1 was changed")
	}

	latest, err := latestConsentVersions([]string{"privacy", "agreement", "nothing"})
	if err != nil || !reflect.DeepEqual(latest, map[string]int{"privacy": 3, "agreement": 1}) {
		t.Errorf("latest = %v, %v", latest, err)
	}
	_, body = adminGet(t, "/admin/consent-texts", asOwner)
	for _, x := range body["texts"].([]any) {
		if m := x.(map[string]any); m["key"] == "privacy" && (m["version"] != float64(3) || m["versions"] != float64(3)) {
			t.Errorf("list row for privacy: %v", m)
		}
	}
	if res, _ := serve(httpGet("/admin/consent-texts", asOwner, map[string][]string{"key": {"nope"}})); res.Status != http.StatusNotFound {
		t.Errorf("unknown key = %d, want 404", res.Status)
	}
}
