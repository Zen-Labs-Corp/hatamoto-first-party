package main

import (
	"sync"
	"testing"
	"time"
)

// reminderSettings is the engine settings of the reminder tests.
func reminderSettings() engineSettings {
	return engineSettings{Loc: time.UTC, ReminderHours: 24, DietDays: 30}
}

// bookedIn confirms a booking and moves its start to hours from the database clock.
func bookedIn(t *testing.T, e *pgEnvT, hours int) {
	t.Helper()
	confirmedFor(t, 2, "19:00", newGuestPG(t, e, 1))
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() + make_interval(hours => $1::int), ends_at = now() + make_interval(hours => $1::int + 2)`, hours)
}

func TestReminderQueuedOncePG(t *testing.T) {
	e := openPG(t)
	bookedIn(t, e, 20)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if _, err := queueReminders(reminderSettings()); err != nil {
				t.Errorf("queue: %v", err)
			}
		}()
	}
	close(gate)
	wg.Wait()
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'reminder' AND at_most_once`); n != 1 {
		t.Errorf("reminders queued = %d, want 1", n)
	}
	if n, _ := queueReminders(reminderSettings()); n != 0 {
		t.Errorf("a second run queued %d", n)
	}
}

func TestReminderSkippedWhenBookedInsideWindowPG(t *testing.T) {
	e := openPG(t)
	res, err := hold(dinnerReq("19:00", 2, newGuestPG(t, e, 1)))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	// The visit is 3 hours away when the guest confirms: no reminder is owed.
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() + interval '3 hours', ends_at = now() + interval '5 hours'`)
	if out := confirmHeld(t, res.Secret); out != "confirmed" {
		t.Fatalf("confirm = %s", out)
	}
	if n, err := queueReminders(reminderSettings()); err != nil || n != 0 {
		t.Errorf("queued %d, %v for a booking made inside the window", n, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'reminder'`); n != 0 {
		t.Errorf("reminder rows = %d", n)
	}
}

func TestReminderNotQueuedForFarOrPastOrCancelledPG(t *testing.T) {
	e := openPG(t)
	bookedIn(t, e, 100)
	if n, _ := queueReminders(reminderSettings()); n != 0 {
		t.Errorf("far booking queued %d", n)
	}
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() - interval '1 hour'`)
	if n, _ := queueReminders(reminderSettings()); n != 0 {
		t.Errorf("past booking queued %d", n)
	}
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() + interval '5 hours', status = 'cancelled'`)
	if n, _ := queueReminders(reminderSettings()); n != 0 {
		t.Errorf("cancelled booking queued %d", n)
	}
}

func TestMailClaimPG(t *testing.T) {
	e := openPG(t)
	bookedIn(t, e, 20)
	// confirm and owner entries come from the confirm statement; add a reminder.
	seed(t, e, `INSERT INTO tb_mail_queue (kind, booking_id, at_most_once) SELECT 'reminder', id, true FROM tb_bookings`)
	seed(t, e, `INSERT INTO tb_mail_queue (kind, booking_id) SELECT 'owner', id FROM tb_bookings`)
	q, err := claimMail(q0(t, e), "reminder")
	if err != nil || q == nil || q.Kind != "reminder" {
		t.Fatalf("claim of a kind = %+v, %v", q, err)
	}
	if q2, _ := claimMail(q.BookingID, "reminder"); q2 != nil {
		t.Error("a claimed entry was taken twice")
	}
	// Sent long ago and the answer lost: an at-least-once entry comes back, an at-most-once one never does.
	seed(t, e, `UPDATE tb_mail_queue SET sending_at = now() - interval '1 hour'`)
	if q, _ := claimMail(q0(t, e), "confirm"); q == nil || q.Kind != "confirm" || q.Attempts != 1 {
		t.Errorf("stale confirm claim = %+v", q)
	}
	seed(t, e, `UPDATE tb_mail_queue SET sending_at = now() - interval '1 hour' WHERE kind = 'reminder'`)
	if q, _ := claimMail(q0(t, e), "reminder"); q != nil {
		t.Errorf("a stale at-most-once entry was taken again: %+v", q)
	}
	// Released with a wait: not due until it passes.
	if err := dbExec(retryMailSQL, count(t, e, `SELECT id FROM tb_mail_queue WHERE kind = 'owner'`), 600); err != nil {
		t.Fatal(err)
	}
	if q, _ := claimMail(q0(t, e), "owner"); q != nil {
		t.Errorf("an entry in backoff was claimed: %+v", q)
	}
}

func q0(t *testing.T, e *pgEnvT) int64 {
	return count(t, e, `SELECT id FROM tb_bookings`)
}

func TestDrainSendsAndDeletesPG(t *testing.T) {
	e := openPG(t)
	bookedIn(t, e, 20)
	if err := drainMail(now().Add(time.Hour), 20); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	sent := len(e.mails)
	e.mu.Unlock()
	if sent < 1 {
		t.Fatal("nothing sent")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue`); n != 0 {
		t.Errorf("entries left = %d", n)
	}
}

func TestDietRetentionPG(t *testing.T) {
	e := openPG(t)
	bookedIn(t, e, 20)
	seed(t, e, `UPDATE tb_bookings SET diet_sealed = 'x'`)
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() - interval '29 days', ends_at = now() - interval '29 days' + interval '2 hours'`)
	batches("diet", dietRetentionSQL, 30, 500)
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE diet_sealed IS NOT NULL`); n != 1 {
		t.Errorf("note deleted early: %d kept", n)
	}
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() - interval '31 days', ends_at = now() - interval '31 days' + interval '2 hours'`)
	batches("diet", dietRetentionSQL, 30, 500)
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE diet_sealed IS NOT NULL`); n != 0 {
		t.Errorf("note kept after the retention time: %d", n)
	}
}

func TestMaintainDropsOldRowsPG(t *testing.T) {
	e := openPG(t)
	bookedIn(t, e, 20)
	seed(t, e, `INSERT INTO tb_meta (key, value, expires_at) VALUES ('ft:old', '1', now() - interval '1 hour'), ('ft:new', '1', now() + interval '1 hour')`)
	seed(t, e, `INSERT INTO tb_bookings (status, service_id, service_name, starts_at, ends_at, party, slots, manage_hash, ics_hash, updated_at)
	  VALUES ('expired', 1, 'Dinner', now(), now(), 2, '{}', 'm1', 'i1', now() - interval '2 days'), ('expired', 1, 'Dinner', now(), now(), 2, '{}', 'm2', 'i2', now())`)
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'expired'`); n != 1 {
		t.Errorf("expired bookings left = %d, want the recent one", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key LIKE 'ft:%'`); n != 1 {
		t.Errorf("form tokens left = %d, want the unexpired one", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key NOT LIKE 'ft:%'`); n == 0 {
		t.Log("no other meta rows (the key row is created on first use)")
	}
}
