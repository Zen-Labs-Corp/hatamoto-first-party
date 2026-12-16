package main

import "hatamoto.dev/sdk"

const (
	suggestFeatureKey = "suggest_feature" // kv: "on" | "off"
	suggestFeatureTTL = 600               // seconds a definitive answer is kept
	probeEntity       = "00000000-0000-0000-0000-000000000000"
)

// suggestEditsOn reports whether core can stage suggested edits. Outside a
// run, a host that knows changeset.entity.suggestions answers phase_denied; a
// host without it answers unknown_function (or unavailable, or
// capability_denied when entities.read is revoked). Only definitive answers
// are cached, so a transient error never switches the feature off.
func suggestEditsOn() bool {
	var cached string
	if ok, err := kvGet(suggestFeatureKey, &cached); err == nil && ok {
		return cached != "off"
	}
	err := callHost(sdk.FnChangesetEntitySuggestions, map[string]any{"entity_ids": []string{probeEntity}}, nil)
	on, sure := probeResult(err)
	if sure {
		word := "off"
		if on {
			word = "on"
		}
		_ = kvSetTTL(suggestFeatureKey, word, suggestFeatureTTL)
	}
	return on
}

// probeResult reads the probe answer: on is whether edits are on, sure
// whether the answer is definitive.
func probeResult(err error) (on, sure bool) {
	switch {
	case err == nil, hostCode(err, sdk.ErrPhaseDenied):
		return true, true
	case hostCode(err, sdk.ErrUnknownFunction), hostCode(err, sdk.ErrUnavailable), hostCode(err, sdk.ErrCapabilityDenied):
		return false, true
	}
	return true, false
}
