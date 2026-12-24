package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestCoursesMode(t *testing.T) {
	for in, want := range map[string]string{"": "auto", "bogus": "auto", "auto": "auto", "on": "on", "off": "off"} {
		if got := (settings{CoursesEnabled: in}).coursesMode(); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestCourseOn(t *testing.T) {
	h := newFakeHost(t)
	cases := []struct {
		mode string
		flag string
		want bool
	}{
		{"off", "1", false}, {"off", "", false}, {"on", "", true}, {"on", "1", true},
		{"auto", "", false}, {"auto", "1", true}, {"", "1", true}, {"auto", "0", false},
	}
	for _, c := range cases {
		delete(h.kv, coursesOnKey)
		if c.flag != "" {
			h.kv[coursesOnKey] = c.flag
		}
		got, err := courseOn(settings{CoursesEnabled: c.mode})
		if err != nil || got != c.want {
			t.Errorf("mode %q flag %q: %v, %v, want %v", c.mode, c.flag, got, err, c.want)
		}
	}
	for _, c := range h.calls {
		if c.fn != sdk.FnKVGet {
			t.Errorf("courseOn made a %s call", c.fn)
		}
	}
}

func TestCourseOnKVError(t *testing.T) {
	h := newFakeHost(t)
	h.hostErr[sdk.FnKVGet] = errors.New("down")
	if on, err := courseOn(settings{}); on || err == nil {
		t.Fatalf("auto with kv error: %v, %v", on, err)
	}
	if on, err := courseOn(settings{CoursesEnabled: "on"}); !on || err != nil {
		t.Fatalf("on needs no kv: %v, %v", on, err)
	}
}

func TestSetCoursesFlag(t *testing.T) {
	h := newFakeHost(t)
	if err := setCoursesFlag(true); err != nil || h.kv[coursesOnKey] != "1" {
		t.Fatalf("set: %v %v", err, h.kv)
	}
	if err := setCoursesFlag(false); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.kv[coursesOnKey]; ok {
		t.Fatal("flag not deleted")
	}
}
