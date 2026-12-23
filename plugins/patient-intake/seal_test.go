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

func TestResponseStepContext(t *testing.T) {
	got := responseStepContext(7, 2)
	if got != "response:7:2" || !sdk.ValidSealContext(got) {
		t.Errorf("context = %q", got)
	}
	got = responseStepContext(9223372036854775807, 99)
	if len(got) > sdk.MaxSealContextBytes || !sdk.ValidSealContext(got) {
		t.Errorf("longest context = %q", got)
	}
}

func TestSealValueRoundTrip(t *testing.T) {
	h := newFakeHost(t)
	ctx := responseStepContext(7, 1)
	sealed, err := sealValue(ctx, "an answer\nin two lines")
	if err != nil || sealed == "" {
		t.Fatalf("sealValue = %q, %v", sealed, err)
	}
	if strings.Contains(sealed, "answer") {
		t.Error("the sealed text holds the plaintext")
	}
	got, ok := openValue(ctx, sealed)
	if !ok || got != "an answer\nin two lines" {
		t.Errorf("openValue = %q, %v", got, ok)
	}
	if h.seal.openCalls() != 1 {
		t.Errorf("open calls = %d, want 1", h.seal.openCalls())
	}
}

func TestSealValueEmptyNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	if s, err := sealValue(responseStepContext(7, 1), ""); s != "" || err != nil {
		t.Errorf("sealValue(empty) = %q, %v", s, err)
	}
	if s, ok := openValue(responseStepContext(7, 1), ""); s != "" || !ok {
		t.Errorf("openValue(empty) = %q, %v", s, ok)
	}
	if h.seal.sealedN != 0 || h.seal.openCalls() != 0 {
		t.Error("an empty value reached the host")
	}
}

func TestSealValueTooLargeRefused(t *testing.T) {
	h := newFakeHost(t)
	_, err := sealValue(responseStepContext(7, 1), strings.Repeat("a", sdk.MaxSealPlaintextBytes+1))
	if !errors.Is(err, errTooLarge) {
		t.Errorf("err = %v, want errTooLarge", err)
	}
	if h.seal.sealedN != 0 {
		t.Error("an oversized value reached the host")
	}
}

func TestSealValueInvalidContextRefused(t *testing.T) {
	h := newFakeHost(t)
	for _, ctx := range []string{"", "bad\x00ctx", strings.Repeat("x", sdk.MaxSealContextBytes+1)} {
		if _, err := sealValue(ctx, "x"); err == nil {
			t.Errorf("sealValue accepted context %q", ctx)
		}
		if got, ok := openValue(ctx, "anything"); ok || got != "" {
			t.Errorf("openValue accepted context %q", ctx)
		}
	}
	if h.seal.sealedN != 0 || h.seal.openCalls() != 0 {
		t.Error("an invalid context reached the host")
	}
}

func TestOpenValueWrongContext(t *testing.T) {
	newFakeHost(t)
	sealed, err := sealValue(responseStepContext(7, 1), "x answer")
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []string{responseStepContext(8, 1), responseStepContext(7, 2), personKeyContext} {
		if got, ok := openValue(ctx, sealed); ok || got != "" {
			t.Errorf("context %q opened another row's value: %q", ctx, got)
		}
	}
}

func TestSealValueHostErrorCarriesNothing(t *testing.T) {
	h := newFakeHost(t)
	h.seal.sealErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret plaintext leak"}
	_, err := sealValue(responseStepContext(7, 1), "plain answer")
	if err == nil {
		t.Fatal("a host error must fail the seal")
	}
	if strings.Contains(err.Error(), "leak") || strings.Contains(err.Error(), "plain answer") {
		t.Errorf("error text carries host or plaintext: %v", err)
	}
	h.seal.sealErr = nil
	h.seal.openErr = errors.New("no key")
	if got, ok := openValue(responseStepContext(7, 1), "anything"); ok || got != "" {
		t.Errorf("openValue after a host error = %q, %v", got, ok)
	}
}
