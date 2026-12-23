package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func mediaGet(role, query string) sdk.HTTPResponse {
	r := adminRequest("GET", routeAdminMedia, role)
	r.Query = map[string][]string{}
	for _, kv := range strings.Split(query, "&") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			r.Query[k] = []string{v}
		}
	}
	resp, err := serve(r)
	if err != nil {
		panic(err)
	}
	return resp
}

func pickerShop(t *testing.T) (*fakeHost, *fakeMedia) {
	t.Helper()
	h := newFakeHost(t)
	m := &fakeMedia{items: map[string]fakeItem{
		pfA: {Filename: "guide.pdf", Folder: "Files"},
		pfB: {Filename: "poster.png", Folder: "Files", PublicURL: "/media/poster.png"},
		pfC: {Filename: "members.pdf", Folder: "Files", Access: map[string]any{"level": "members"}},
		pfD: {Filename: "other.pdf", Folder: "Other"},
	}}
	callHost = m.wrap(callHost)
	return h, m
}

func TestMediaPickerListsOnlyPrivateItems(t *testing.T) {
	pickerShop(t)
	resp := mediaGet("owner", "folder=Files")
	if resp.Status != 200 || !strings.Contains(resp.Body, pfA) || !strings.Contains(resp.Body, `"filename":"guide.pdf"`) {
		t.Fatalf("list = %d %s", resp.Status, resp.Body)
	}
	for _, hidden := range []string{pfB, pfC, pfD, "poster.png", "members.pdf"} {
		if strings.Contains(resp.Body, hidden) {
			t.Errorf("the picker shows %s: %s", hidden, resp.Body)
		}
	}
	if !strings.Contains(resp.Body, `"next":0`) {
		t.Errorf("a short page has a next page: %s", resp.Body)
	}
	if all := mediaGet("owner", ""); !strings.Contains(all.Body, pfD) {
		t.Errorf("no folder lists every folder: %s", all.Body)
	}
}

func TestMediaPickerEditorNoMediaCall(t *testing.T) {
	pickerShop(t)
	calls := 0
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMediaList {
			calls++
		}
		return inner(fn, args, out)
	}
	if resp := mediaGet("editor", "folder=Files"); resp.Status != 403 || calls != 0 {
		t.Errorf("editor = %d, media calls %d", resp.Status, calls)
	}
}

func TestMediaPickerBadQuery(t *testing.T) {
	pickerShop(t)
	for _, q := range []string{"folder=" + strings.Repeat("a", 62), "folder=a/b", "folder=a%3Cb", "folder=//x", "offset=-1", "offset=x", "offset=10001"} {
		if resp := mediaGet("owner", q); resp.Status != 400 {
			t.Errorf("%s = %d", q, resp.Status)
		}
	}
	if resp := mediaGet("owner", "folder=/Files&offset=10000"); resp.Status != 200 {
		t.Errorf("good query = %d", resp.Status)
	}
}

func TestMediaPickerHostError(t *testing.T) {
	pickerShop(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMediaList {
			return hostErrorf(sdk.ErrUnavailable, "down")
		}
		return inner(fn, args, out)
	}
	if resp := mediaGet("owner", ""); resp.Status != 503 {
		t.Errorf("host error = %d", resp.Status)
	}
}

func TestMediaPickerNextPage(t *testing.T) {
	_, m := pickerShop(t)
	for i := 0; i < mediaPageSize; i++ {
		id := "00000000-0000-4000-8000-" + strings.Repeat("0", 11) + string(rune('a'+i%26)) + string(rune('a'+i/26))
		m.items[id] = fakeItem{Filename: "f.pdf", Folder: "Big"}
	}
	resp := mediaGet("owner", "folder=Big")
	if resp.Status != 200 || !strings.Contains(resp.Body, `"next":50`) {
		t.Errorf("full page = %d %s", resp.Status, resp.Body)
	}
}
