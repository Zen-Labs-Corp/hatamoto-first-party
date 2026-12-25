package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// stayInfoFake is an in-memory stay_info table behind the check-in host.
type stayInfoFake struct {
	h     *checkinHost
	row   *stayInfo
	saves int
}

// newStayInfoFake answers the stay info statements: "h1" is a whole home,
// "r1" a hotel room.
func newStayInfoFake(t *testing.T) *stayInfoFake {
	f := &stayInfoFake{h: newCheckinHost(t)}
	f.h.db = func(c call) (string, error) {
		switch c.sql {
		case homeNameSQL:
			if c.args[0] == "h1" {
				return `"Larch Cabin"`, nil
			}
			return "null", nil
		case readStayInfoSQL:
			if f.row == nil {
				return "null", nil
			}
			b, _ := json.Marshal(map[string]string{
				"room_type_id": f.row.RoomTypeID, "address": f.row.Address, "arrival_window": f.row.ArrivalWindow,
				"directions": f.row.Directions, "access_code_sealed": f.row.AccessCodeSealed,
				"wifi_name": f.row.WifiName, "wifi_password_sealed": f.row.WifiPasswordSealed,
				"updated_at": "2027-01-02T03:04:05Z",
			})
			return string(b), nil
		case saveStayInfoSQL:
			f.saves++
			f.apply(c.args)
		}
		return "null", nil
	}
	return f
}

// apply mimics saveStayInfoSQL on the stored row.
func (f *stayInfoFake) apply(a []any) {
	if f.row == nil {
		f.row = &stayInfo{RoomTypeID: a[0].(string)}
	}
	f.row.Address, f.row.ArrivalWindow, f.row.Directions, f.row.WifiName = a[1].(string), a[2].(string), a[3].(string), a[4].(string)
	merge := func(dst *string, v any, clear bool) {
		switch {
		case clear:
			*dst = ""
		case v != nil:
			*dst = v.(string)
		}
	}
	merge(&f.row.AccessCodeSealed, a[5], a[7].(bool))
	merge(&f.row.WifiPasswordSealed, a[6], a[8].(bool))
}

// sdkReq is a request of the stay info route.
func sdkReq(method, pattern string, pv map[string]string, u *sdk.HTTPUser, body string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern, PathValues: pv, User: u, Body: body}
}

// adminGetPV runs a GET with path values.
func adminGetPV(t *testing.T, pattern string, pv map[string]string, u *sdk.HTTPUser) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdkReq(http.MethodGet, pattern, pv, u, ""))
}

var stayPathValues = map[string]string{"room_type": "h1"}

const stayPattern = "/admin/stayinfo/{room_type}"

func TestStayInfoAdminOwnerOnly(t *testing.T) {
	f := newStayInfoFake(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		res, err := serve(sdkReq(method, stayPattern, stayPathValues, asEditor, `{}`))
		if err != nil || res.Status != http.StatusForbidden {
			t.Errorf("%s as editor = %d, %v", method, res.Status, err)
		}
	}
	if len(f.h.calls) != 0 {
		t.Errorf("editor made %d host calls", len(f.h.calls))
	}
}

func TestStayInfoAdminRoomIs404(t *testing.T) {
	f := newStayInfoFake(t)
	if code, _ := adminGetPV(t, stayPattern, map[string]string{"room_type": "r1"}, asOwner); code != http.StatusNotFound {
		t.Errorf("GET room = %d", code)
	}
	if code, _ := adminPost(t, stayPattern, map[string]string{"room_type": "r1"}, asOwner, `{"address":"x","access_code":"4819"}`); code != http.StatusNotFound {
		t.Errorf("POST room = %d", code)
	}
	if code, _ := adminGetPV(t, stayPattern, map[string]string{"room_type": "bad id!"}, asOwner); code != http.StatusNotFound {
		t.Errorf("GET bad id = %d", code)
	}
	if f.saves != 0 || len(f.h.callsOf("data.seal")) != 0 {
		t.Error("a room type was sealed or saved")
	}
}

func TestStayInfoAdminPostSealsAndGetHints(t *testing.T) {
	f := newStayInfoFake(t)
	body := `{"address":"1 Larch Lane","arrival_window":"16:00-20:00","directions":"Turn left","wifi_name":"Larch","access_code":"4819","wifi_password":"pine-cone"}`
	code, _ := adminPost(t, stayPattern, stayPathValues, asOwner, body)
	if code != http.StatusOK {
		t.Fatalf("POST = %d", code)
	}
	saved := f.h.callsOf("db.exec")[0]
	for i, plain := range map[int]string{5: "4819", 6: "pine-cone"} {
		s, _ := saved.args[i].(string)
		if s == "" || s == plain || !strings.HasPrefix(s, "fake-seal:") {
			t.Errorf("arg %d = %q, want fake seal text", i+1, s)
		}
	}
	if got := f.h.opened; len(got) != 2 {
		t.Errorf("opened contexts = %v", got)
	}
	res, err := serve(sdkReq(http.MethodGet, stayPattern, stayPathValues, asOwner, ""))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("GET = %d, %v", res.Status, err)
	}
	for _, want := range []string{`"access_code_hint":"•••• 19"`, `"wifi_password_hint":"•••• ne"`, `"has_access_code":true`,
		`"address":"1 Larch Lane"`, `"check_in_from":"15:00"`, `"guide_days_before":7`, `"name":"Larch Cabin"`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("GET body lacks %s: %s", want, res.Body)
		}
	}
	for _, bad := range []string{"4819", "pine-cone", "fake-seal"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("GET body contains %q", bad)
		}
	}
	scanForSecrets(t, f.h, saveStayInfoSQL, "4819", "pine-cone")
}

func TestStayInfoAdminEmptyKeepsClearClears(t *testing.T) {
	f := newStayInfoFake(t)
	adminPost(t, stayPattern, stayPathValues, asOwner, `{"address":"a","access_code":"4819","wifi_password":"pine-cone"}`)
	code0, wifi0 := f.row.AccessCodeSealed, f.row.WifiPasswordSealed

	// Empty and missing secrets keep what is stored.
	adminPost(t, stayPattern, stayPathValues, asOwner, `{"address":"b","access_code":"","wifi_name":"w"}`)
	if f.row.AccessCodeSealed != code0 || f.row.WifiPasswordSealed != wifi0 || f.row.Address != "b" {
		t.Errorf("keep failed: %+v", f.row)
	}
	last := f.h.callsOf("db.exec")[1]
	if last.args[5] != nil || last.args[6] != nil {
		t.Errorf("keep args = %v %v, want nil", last.args[5], last.args[6])
	}

	// The clear flag removes one secret only.
	_, body := adminPost(t, stayPattern, stayPathValues, asOwner, `{"address":"b","clear_access_code":true}`)
	if f.row.AccessCodeSealed != "" || f.row.WifiPasswordSealed != wifi0 {
		t.Errorf("clear failed: %+v", f.row)
	}
	info, _ := body["stay_info"].(map[string]any)
	if info["has_access_code"] != false || info["has_wifi_password"] != true {
		t.Errorf("reply flags = %v", info)
	}
}

func TestStayInfoAdminSealErrorStoresNothing(t *testing.T) {
	f := newStayInfoFake(t)
	f.h.sealErr = errors.New("sealing off")
	code, _ := adminPost(t, stayPattern, stayPathValues, asOwner, `{"address":"a","access_code":"4819","wifi_password":"pine-cone"}`)
	if code != http.StatusServiceUnavailable {
		t.Errorf("POST = %d, want 503", code)
	}
	if f.saves != 0 || f.row != nil {
		t.Error("a half update was stored")
	}
	scanForSecrets(t, f.h, "", "4819", "pine-cone")
}

func TestStayInfoAdminHintWhenCannotOpen(t *testing.T) {
	f := newStayInfoFake(t)
	adminPost(t, stayPattern, stayPathValues, asOwner, `{"access_code":"4819"}`)
	f.h.openErr = errors.New("no key")
	res, _ := serve(sdkReq(http.MethodGet, stayPattern, stayPathValues, asOwner, ""))
	if !strings.Contains(res.Body, `"access_code_hint":"sealed"`) || strings.Contains(res.Body, "4819") {
		t.Errorf("body = %s", res.Body)
	}
}

func TestStayInfoAdminBadBody(t *testing.T) {
	f := newStayInfoFake(t)
	for _, body := range []string{`{"address":"a","colour":"red"}`, `{"address":1}`, `not json`, `{} {}`} {
		if code, _ := adminPost(t, stayPattern, stayPathValues, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%q = %d, want 400", body, code)
		}
	}
	if f.saves != 0 {
		t.Error("a bad body was stored")
	}
}

func TestStayInfoAdminCapsFields(t *testing.T) {
	f := newStayInfoFake(t)
	long, _ := json.Marshal(map[string]string{"address": strings.Repeat("ä", 400), "wifi_name": "a\x00b"})
	adminPost(t, stayPattern, stayPathValues, asOwner, string(long))
	if n := len([]rune(f.row.Address)); n != maxStayAddress {
		t.Errorf("address runes = %d", n)
	}
	if f.row.WifiName != "a b" {
		t.Errorf("wifi name = %q", f.row.WifiName)
	}
}
