package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// Handlers for hooks the manifest makes core call before their feature ships.
// Each one changes nothing and never fails; later parts replace them.
func init() {
	guest.OnFilter(sdk.RenderPage, func(p sdk.PageContext) (sdk.PageContext, error) { return p, nil })
	guest.OnFilter(sdk.BuilderData, func(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) { return r, nil })
	guest.OnCron("mail", func(sdk.CronEvent) error { return nil })
	guest.OnCron("tidy", func(sdk.CronEvent) error { return nil })
	guest.OnRunStep(func(sdk.RunStep) (sdk.RunStepResult, error) {
		_ = guest.RunFail(callHost, "not ready")
		return sdk.RunStepResult{}, nil
	})
}
