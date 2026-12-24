package main

import (
	"errors"
	"strings"
	"testing"
)

func certLessons() []listedEntity {
	return []listedEntity{
		{ID: "l1", Name: "One", ParentID: "c1", Path: "/courses/a/one", Attributes: map[string]any{"duration_minutes": float64(10)}},
		{ID: "l2", Name: "Two", ParentID: "c1", Path: "/courses/a/two", Attributes: map[string]any{"duration_minutes": float64(25)}},
		{ID: "x1", Name: "Other", ParentID: "c2", Path: "/courses/b/one"},
	}
}

func TestCourseFinishedRule(t *testing.T) {
	ls := certLessons()
	cases := []struct {
		name   string
		course string
		done   []string
		ok     bool
		n, min int
	}{
		{"all done", "c1", []string{"l1", "l2"}, true, 2, 35},
		{"extra ticks are fine", "c1", []string{"l1", "l2", "x1"}, true, 2, 35},
		{"one missing", "c1", []string{"l1"}, false, 2, 35},
		{"none done", "c1", nil, false, 2, 35},
		{"other course lesson does not count", "c1", []string{"l1", "x1"}, false, 2, 35},
		{"empty outline", "c9", []string{"l1", "l2"}, false, 0, 0},
	}
	for _, c := range cases {
		ok, n, min := courseFinished(ls, c.course, c.done)
		if ok != c.ok || n != c.n || min != c.min {
			t.Errorf("%s: got %v %d %d, want %v %d %d", c.name, ok, n, min, c.ok, c.n, c.min)
		}
	}
}

func TestNormCode(t *testing.T) {
	good := map[string]string{"7KQ29MXD": "7KQ29MXD", "7kq2-9mxd": "7KQ29MXD", " 7KQ2 9MXD ": "7KQ29MXD", "7KQ2-9MXD": "7KQ29MXD"}
	for in, want := range good {
		if got, ok := normCode(in); !ok || got != want {
			t.Errorf("normCode(%q) = %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "7KQ29MX", "7KQ29MXDD", "7KQ29MX0", "7KQ29MXI", "7KQ29MXO", "7KQ29MX1", "7KQ2_9MXD", "7KQ29MXé"} {
		if got, ok := normCode(in); ok {
			t.Errorf("normCode(%q) accepted as %q", in, got)
		}
	}
	if showCode("7KQ29MXD") != "7KQ2-9MXD" {
		t.Error("showCode")
	}
}

func TestNewCertCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		c := newCertCode()
		if len(c) != 8 {
			t.Fatalf("length %d", len(c))
		}
		if _, ok := normCode(c); !ok || strings.ToUpper(c) != c {
			t.Fatalf("code %q outside the alphabet", c)
		}
		seen[c] = true
	}
	if len(seen) < 1990 {
		t.Errorf("only %d distinct codes in 2000", len(seen))
	}
}

type certDB struct {
	exists  []string // answers of sqlCertExists in order
	inserts []string // cells of sqlCertInsert in order
	codes   []string
}

func (d *certDB) install(h *fakeHost) {
	h.db[sqlCertExists] = func(a []any) (string, int64, error) {
		s := d.exists[0]
		d.exists = d.exists[1:]
		return s, 0, nil
	}
	h.db[sqlCertInsert] = func(a []any) (string, int64, error) {
		d.codes = append(d.codes, a[2].(string))
		s := d.inserts[0]
		d.inserts = d.inserts[1:]
		return s, 0, nil
	}
}

func TestIssueCertificate(t *testing.T) {
	row := `{"code":"7KQ29MXD","title":"Go","email":"ada@example.com","name":"Ada"}`
	t.Run("creates", func(t *testing.T) {
		h := newFakeHost(t)
		d := &certDB{exists: []string{"false"}, inserts: []string{row}}
		d.install(h)
		got, err := issueCertificate(1, "c1", 2, 35)
		if err != nil || got == nil || got.Code != "7KQ29MXD" || got.Email != "ada@example.com" {
			t.Fatalf("got %+v %v", got, err)
		}
	})
	t.Run("already has one", func(t *testing.T) {
		h := newFakeHost(t)
		d := &certDB{exists: []string{"true"}}
		d.install(h)
		if got, err := issueCertificate(1, "c1", 2, 35); got != nil || err != nil {
			t.Fatalf("got %+v %v", got, err)
		}
		if len(d.codes) != 0 {
			t.Error("inserted although one exists")
		}
	})
	t.Run("lost race returns nothing so no mail", func(t *testing.T) {
		h := newFakeHost(t)
		d := &certDB{exists: []string{"false", "true"}, inserts: []string{"null"}}
		d.install(h)
		if got, err := issueCertificate(1, "c1", 2, 35); got != nil || err != nil {
			t.Fatalf("got %+v %v", got, err)
		}
	})
	t.Run("code collision retries with a new code", func(t *testing.T) {
		h := newFakeHost(t)
		d := &certDB{exists: []string{"false", "false"}, inserts: []string{"null", row}}
		d.install(h)
		got, err := issueCertificate(1, "c1", 2, 35)
		if err != nil || got == nil || len(d.codes) != 2 || d.codes[0] == d.codes[1] {
			t.Fatalf("got %+v %v codes %v", got, err, d.codes)
		}
	})
	t.Run("gives up after three tries", func(t *testing.T) {
		h := newFakeHost(t)
		d := &certDB{exists: []string{"false", "false", "false", "false"}, inserts: []string{"null", "null", "null"}}
		d.install(h)
		if got, err := issueCertificate(1, "c1", 2, 35); got != nil || err == nil {
			t.Fatalf("got %+v %v", got, err)
		}
	})
	t.Run("host error", func(t *testing.T) {
		h := newFakeHost(t)
		h.db[sqlCertExists] = func([]any) (string, int64, error) { return "", 0, errors.New("boom") }
		if got, err := issueCertificate(1, "c1", 2, 35); got != nil || err == nil {
			t.Fatalf("got %+v %v", got, err)
		}
	})
}
