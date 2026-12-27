package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

// refuseThen answers the main statement with a database refusal and the
// follow-up state query with check (an error when it is nil).
func refuseThen(h *fakeHost, followUp, check string, checks *int) {
	h.answer = func(c call) (string, error) {
		if c.sql == followUp {
			*checks++
			if check == "" {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable}
			}
			return check, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: anything"}
	}
}

func TestActiveBookingBookSeat(t *testing.T) {
	h := newFakeHost(t)
	checks := 0

	refuseThen(h, activeBookingSQL, `true`, &checks)
	if res, err := bookSeat(bookArgs{Session: 1, Customer: 2}); err != nil || res.Reason != "already" {
		t.Fatalf("held: %+v %v", res, err)
	}
	if got := h.calls[len(h.calls)-1].args; len(got) != 2 || got[0] != int64(1) || got[1] != int64(2) {
		t.Errorf("follow-up args %v", got)
	}

	refuseThen(h, activeBookingSQL, `false`, &checks)
	if _, err := bookSeat(bookArgs{Session: 1, Customer: 2}); err == nil {
		t.Error("no active booking: the refusal must be returned")
	}

	// the check itself failing returns the original error
	refuseThen(h, activeBookingSQL, "", &checks)
	_, err := bookSeat(bookArgs{Session: 1, Customer: 2})
	var he *sdk.HostError
	if !errors.As(err, &he) || he.Code != sdk.ErrInvalidArgument {
		t.Errorf("check failed: got %v, want the original refusal", err)
	}

	// a host error that is not a refusal is not checked
	checks = 0
	h.answer = func(c call) (string, error) {
		if c.sql == activeBookingSQL {
			checks++
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable}
	}
	if _, err := bookSeat(bookArgs{Session: 1, Customer: 2}); err == nil || checks != 0 {
		t.Errorf("unavailable: err %v, %d follow-up queries", err, checks)
	}
}

func TestActiveBookingRebook(t *testing.T) {
	h := newFakeHost(t)
	checks := 0

	refuseThen(h, activeBookingOfSQL, `true`, &checks)
	if res, err := rebookSeat(9); err != nil || res != "already" {
		t.Fatalf("held: %q %v", res, err)
	}
	refuseThen(h, activeBookingOfSQL, `false`, &checks)
	if _, err := rebookSeat(9); err == nil {
		t.Error("no other active booking: the refusal must be returned")
	}
	checks = 0
	h.answer = func(c call) (string, error) {
		if c.sql == activeBookingOfSQL {
			checks++
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable}
	}
	if _, err := rebookSeat(9); err == nil || checks != 0 {
		t.Errorf("unavailable: err %v, %d follow-up queries", err, checks)
	}
}

func TestActiveBookingSQLShape(t *testing.T) {
	assertGuardWords(t, activeBookingSQL)
	assertGuardWords(t, activeBookingOfSQL)
}
