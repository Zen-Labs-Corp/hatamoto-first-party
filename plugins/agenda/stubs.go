package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// Handlers for hooks the manifest makes core call before their feature ships.
// The handler changes nothing and never fails; a later part replaces it.
func init() {
	guest.OnRunStep(func(sdk.RunStep) (sdk.RunStepResult, error) {
		_ = guest.RunFail(callHost, "not ready")
		return sdk.RunStepResult{}, nil
	})
}
