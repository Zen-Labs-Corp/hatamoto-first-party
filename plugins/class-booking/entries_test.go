package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

// A kit with no classes has no class content type: the host answers not_found
// for the list, which is an empty list (the Timetable tab used to show a red
// "could not be read" notice on such a site).
func TestListEntriesMissingSchemaIsEmpty(t *testing.T) {
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrNotFound, Message: "unknown schema"}
	}
	got, err := listEntries(classSchema)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want an empty list and no error", got, err)
	}
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	if _, err := listEntries(classSchema); err == nil {
		t.Error("an unavailable host must still be an error")
	}
}
