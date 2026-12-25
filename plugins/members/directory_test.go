package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// TestDirectoryNoMembersOnlyLeak asks for a members-only value of every field
// kind as every kind of visitor, in both modes. The fake database hands the
// value back whatever keys are asked for, so only the plugin's own filtering
// can keep it out of the page.
func TestDirectoryNoMembersOnlyLeak(t *testing.T) {
	const secret = "https://secret.example/members-only-7731" // a URL, so the url kind would show it
	viewers := map[string]dirViewer{
		"anonymous": {Anonymous: true},
		"free":      {MemberID: 1},
		"lapsed":    {MemberID: 2},
		"current":   {MemberID: 3, Current: true},
	}
	for _, kind := range directoryKinds {
		for _, mode := range []string{"public", "members"} {
			for name, v := range viewers {
				t.Run(kind+"/"+mode+"/"+name, func(t *testing.T) {
					h := directoryHost(t, 1, `[]`)
					s := settings{DirectoryEnabled: true, DirectoryMode: mode}
					d := normaliseFields([]directoryField{
						{Key: "town", Label: "Town", Kind: "text", Visibility: "public"},
						{Key: "secret", Label: "Secret", Kind: kind, Visibility: "members", Options: []string{secret}},
					})
					var keys []string
					h.db[sqlDirectoryValues] = func(a []any) (string, int64, error) {
						keys = append(keys, fmt.Sprint(a[1]))
						return `[{"member_id":1,"key":"secret","value":"` + secret + `"},{"member_id":1,"key":"town","value":"Leeds"}]`, 0, nil
					}
					h.db[sqlDirectoryProfile] = func([]any) (string, int64, error) {
						return `[{"member_id":1,"slug":"m-1","name":"Member 1","since":2020,"tier":"pro"}]`, 0, nil
					}
					list := directoryContent(dirQuery{}, v, d, s)
					profile := profileContent("m-1", v, d, s)
					seen := mustJSON(list) + mustJSON(profile) +
						renderSection(t, directoryType, list) + renderSection(t, profileType, profile)
					if v.Current {
						if !strings.Contains(seen, secret) {
							t.Errorf("a current member should see the members-only value")
						}
					} else {
						if strings.Contains(seen, secret) {
							t.Errorf("secret leaked to %s in %s mode", name, mode)
						}
						for _, k := range keys {
							if strings.Contains(k, "secret") {
								t.Errorf("keys argument asks for the members-only field: %s", k)
							}
						}
					}
					if mode == "members" && !v.Current && len(h.dbCalls()) != 0 {
						t.Errorf("a locked view reached the database")
					}
				})
			}
		}
	}

	t.Run("sitemap", func(t *testing.T) {
		h, _ := sitemapSetup(t, `{"directory_enabled":true}`)
		out, err := sitemapFilter(miscFile)
		raw, _ := json.Marshal(out)
		if err != nil || strings.Contains(string(raw), secret) {
			t.Errorf("%v %s", err, raw)
		}
		for _, c := range h.dbCalls() {
			if strings.Contains(c.sql, "listing_values") {
				t.Errorf("the sitemap reads values: %.80s", c.sql)
			}
		}
	})
}

func TestDirectoryOffRoutes(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"directory_enabled":false}`
	out, err := sitemapFilter(miscFile)
	if err != nil || len(out.Add) != len(miscFile.Add) {
		t.Errorf("sitemap changed: %v %+v", err, out.Add)
	}
	for _, c := range h.calls {
		if c.fn != sdk.FnSettingsGet {
			t.Errorf("host call %s with the directory off", c.fn)
		}
	}
}
