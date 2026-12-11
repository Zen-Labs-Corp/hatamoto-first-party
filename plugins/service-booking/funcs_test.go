package main

import (
	"encoding/json"
	"testing"
)

func TestFuncStubsRenderNothing(t *testing.T) {
	h := newFakeHost(t)
	for _, name := range []string{funcPriceLine, funcBookable, funcStaffLine} {
		for _, args := range [][]json.RawMessage{nil, {json.RawMessage(`"x"`)}} {
			if got, err := stubFunc(args); got != "" || err != nil {
				t.Errorf("%s(%v) = %q, %v; want empty, nil", name, args, got, err)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a stub made host calls: %+v", h.calls)
	}
}
