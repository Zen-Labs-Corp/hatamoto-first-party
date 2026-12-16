package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestProbeResult(t *testing.T) {
	he := func(code string) error { return &sdk.HostError{Code: code, Message: "x"} }
	for _, tc := range []struct {
		name     string
		err      error
		on, sure bool
	}{
		{"nil", nil, true, true},
		{"phase_denied", he(sdk.ErrPhaseDenied), true, true},
		{"unknown_function", he(sdk.ErrUnknownFunction), false, true},
		{"unavailable", he(sdk.ErrUnavailable), false, true},
		{"capability_denied", he(sdk.ErrCapabilityDenied), false, true},
		{"internal", he(sdk.ErrInternal), true, false},
		{"plain error", errors.New("boom"), true, false},
	} {
		if on, sure := probeResult(tc.err); on != tc.on || sure != tc.sure {
			t.Errorf("%s: got (%v, %v), want (%v, %v)", tc.name, on, sure, tc.on, tc.sure)
		}
	}
}

// probeHost wraps the fake host so changeset.entity.suggestions answers err
// and counts its calls.
func probeHost(t *testing.T, err error) (*fakeHost, *int) {
	h := newFakeHost(t)
	inner := callHost
	probes := new(int)
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnChangesetEntitySuggestions {
			return inner(fn, args, out)
		}
		*probes++
		return err
	}
	return h, probes
}

func TestSuggestEditsOnCachesSureAnswers(t *testing.T) {
	h, probes := probeHost(t, &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "x"})
	if !suggestEditsOn() || string(h.kv[suggestFeatureKey]) != `"on"` {
		t.Fatalf("phase_denied: kv = %s", h.kv[suggestFeatureKey])
	}
	if !suggestEditsOn() || *probes != 1 {
		t.Errorf("second call probed again (%d probes)", *probes)
	}

	h, _ = probeHost(t, &sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "x"})
	if suggestEditsOn() || string(h.kv[suggestFeatureKey]) != `"off"` {
		t.Fatalf("unknown_function: kv = %s", h.kv[suggestFeatureKey])
	}

	h, _ = probeHost(t, &sdk.HostError{Code: sdk.ErrInternal, Message: "x"})
	if !suggestEditsOn() || len(h.kvSets) != 0 {
		t.Errorf("internal: want on and nothing cached, kv sets = %v", h.kvSets)
	}

	h, probes = probeHost(t, nil)
	h.kv[suggestFeatureKey] = []byte(`"off"`)
	if suggestEditsOn() || *probes != 0 {
		t.Errorf("a cached off must short-circuit (%d probes)", *probes)
	}
}
