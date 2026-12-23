package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/sdk"
)

// sealFake answers data.seal and data.open for the fake hosts. A sealed value
// opens only with the context it was sealed with. It is safe for concurrent use.
type sealFake struct {
	mu      sync.Mutex
	sealed  map[string][2]string // sealed text -> context, plaintext
	sealErr error
	openErr error
	sealedN int
	opened  []string // the context of each open call
}

func fakeSealText(ctx, plain string) string {
	sum := sha256.Sum256([]byte(ctx + "\x00" + plain))
	return "fake-seal:" + hex.EncodeToString(sum[:])[:40]
}

// handle serves one host call; ok is false for any other function.
func (s *sealFake) handle(fn string, args, out any) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch fn {
	case sdk.FnDataSeal:
		if s.sealErr != nil {
			return true, s.sealErr
		}
		a := args.(sdk.DataSealArgs)
		text := fakeSealText(a.Context, a.Plaintext)
		if s.sealed == nil {
			s.sealed = map[string][2]string{}
		}
		s.sealed[text] = [2]string{a.Context, a.Plaintext}
		s.sealedN++
		return true, jsonInto(`{"sealed":"`+text+`"}`, out)
	case sdk.FnDataOpen:
		a := args.(sdk.DataOpenArgs)
		s.opened = append(s.opened, a.Context)
		if s.openErr != nil {
			return true, s.openErr
		}
		e, found := s.sealed[a.Sealed]
		if !found || e[0] != a.Context {
			return true, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot open"}
		}
		b, _ := json.Marshal(sdk.DataOpenResult{Plaintext: e[1]})
		return true, jsonInto(string(b), out)
	}
	return false, nil
}

func (s *sealFake) openCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.opened)
}

func TestClientSealContext(t *testing.T) {
	got := clientSealContext(7, sealNote)
	if got != "client:7:note" || !sdk.ValidSealContext(got) {
		t.Errorf("note context = %q", got)
	}
	got = clientSealContext(9223372036854775807, sealTest)
	if got != "client:9223372036854775807:test" || len(got) > sdk.MaxSealContextBytes || !sdk.ValidSealContext(got) {
		t.Errorf("test context = %q", got)
	}
}

func TestSealClientRoundTrip(t *testing.T) {
	h := newFakeHost(t)
	sealed, err := sealClient(7, sealNote, "prefers the quiet chair\nallergic to X")
	if err != nil || sealed == "" {
		t.Fatalf("sealClient = %q, %v", sealed, err)
	}
	if strings.Contains(sealed, "quiet") {
		t.Error("the sealed text holds the plaintext")
	}
	got, ok := openClient(7, sealNote, sealed)
	if !ok || got != "prefers the quiet chair\nallergic to X" {
		t.Errorf("openClient = %q, %v", got, ok)
	}
	if h.seal.openCalls() != 1 {
		t.Errorf("open calls = %d, want 1", h.seal.openCalls())
	}
}

func TestSealClientEmptyNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	if s, err := sealClient(7, sealTest, ""); s != "" || err != nil {
		t.Errorf("sealClient(empty) = %q, %v", s, err)
	}
	if s, ok := openClient(7, sealTest, ""); s != "" || !ok {
		t.Errorf("openClient(empty) = %q, %v", s, ok)
	}
	if h.seal.sealedN != 0 || h.seal.openCalls() != 0 {
		t.Error("an empty value reached the host")
	}
}

func TestOpenClientWrongContext(t *testing.T) {
	newFakeHost(t)
	sealed, err := sealClient(7, sealNote, "x note")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id    int64
		field string
	}{{8, sealNote}, {7, sealTest}} {
		if got, ok := openClient(c.id, c.field, sealed); ok || got != "" {
			t.Errorf("client %d %s opened another row's value: %q", c.id, c.field, got)
		}
	}
}

func TestSealClientHostError(t *testing.T) {
	h := newFakeHost(t)
	h.seal.sealErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret plaintext leak"}
	_, err := sealClient(7, sealNote, "plain note")
	if err == nil {
		t.Fatal("a host error must fail the seal")
	}
	if strings.Contains(err.Error(), "leak") || strings.Contains(err.Error(), "plain note") {
		t.Errorf("error text carries host or plaintext: %v", err)
	}
	h.seal.sealErr = nil
	h.seal.openErr = errors.New("no key")
	if got, ok := openClient(7, sealNote, "anything"); ok || got != "" {
		t.Errorf("openClient on a host error = %q, %v", got, ok)
	}
}

func TestSealClientTooLarge(t *testing.T) {
	h := newFakeHost(t)
	if _, err := sealClient(7, sealNote, strings.Repeat("a", sdk.MaxSealPlaintextBytes+1)); err == nil {
		t.Error("an oversized value must be refused")
	}
	if h.seal.sealedN != 0 {
		t.Error("an oversized value reached the host")
	}
}

func TestSealedTextHasNoPlaintext(t *testing.T) {
	newFakeHost(t)
	plain := "Brennan keeps a spare key"
	sealed, err := sealClient(3, sealNote, plain)
	if err != nil || strings.Contains(sealed, plain) || strings.Contains(sealed, "Brennan") {
		t.Errorf("sealed = %q, %v", sealed, err)
	}
}

func TestStaffSealContextAndRoundTrip(t *testing.T) {
	h := newFakeHost(t)
	if got := staffSealContext(7); got != "staff:7:video_link" || !sdk.ValidSealContext(got) {
		t.Errorf("context = %q", got)
	}
	sealed, err := sealStaff(7, "https://meet.example/room-7")
	if err != nil || sealed == "" || strings.Contains(sealed, "meet.example") {
		t.Fatalf("sealStaff = %q, %v", sealed, err)
	}
	if got, ok := openStaff(7, sealed); !ok || got != "https://meet.example/room-7" {
		t.Errorf("openStaff = %q, %v", got, ok)
	}
	if got, ok := openStaff(8, sealed); ok || got != "" {
		t.Errorf("another person opened the link: %q", got)
	}
	if s, err := sealStaff(7, ""); s != "" || err != nil {
		t.Errorf("sealStaff(empty) = %q, %v", s, err)
	}
	if _, err := sealStaff(7, strings.Repeat("a", sdk.MaxSealPlaintextBytes+1)); err == nil {
		t.Error("an oversized link was sealed")
	}
	if h.seal.sealedN != 1 {
		t.Errorf("seal calls = %d, want 1", h.seal.sealedN)
	}
}
