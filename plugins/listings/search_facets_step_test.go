package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStepOptionsHugeBoundsTerminate(t *testing.T) {
	cases := []struct {
		name string
		step string
		raw  string
	}{
		{"large integer", "", `{"lo":1e16,"hi":1e16}`},
		{"small step", "0.0001", `{"lo":1e12,"hi":1e12}`},
	}
	for _, c := range cases {
		done := make(chan []option, 1)
		go func() {
			done <- stepOptions(filterSpec{Kind: "min", Step: c.step}, "", json.RawMessage(c.raw))
		}()
		select {
		case opts := <-done:
			if len(opts) != 0 {
				t.Errorf("%s: options = %v, want none", c.name, opts)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: stepOptions did not return", c.name)
		}
	}
}
