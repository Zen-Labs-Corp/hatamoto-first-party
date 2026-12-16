package main

import (
	"os"
	"testing"
	"time"
)

// TestMain fixes the clock so dates in the tests are stable.
func TestMain(m *testing.M) {
	now = func() time.Time { return time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC) }
	os.Exit(m.Run())
}
