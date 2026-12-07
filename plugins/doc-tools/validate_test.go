package main

import "testing"

func TestCleanPath(t *testing.T) {
	long := "/" + string(make([]byte, 512))
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"/a", "/a", true},
		{"/a?x=1", "/a?x=1", true},
		{"/caf\u00e9", "/caf%C3%A9", true},
		{"//evil.example", "", false},
		{"/\\evil", "", false},
		{"/a b", "", false},
		{"/a\x01", "", false},
		{"http://x", "", false},
		{"", "", false},
		{long, "", false},
	} {
		got, ok := cleanPath(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("cleanPath(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
