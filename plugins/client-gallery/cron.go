package main

import (
	"hatamoto.dev/sdk"
)

// Statements of the expiry job, one per call.
const (
	sqlPurgeSessions   = `DELETE FROM cg_sessions WHERE expires_at < now()`
	sqlPurgeFails      = `DELETE FROM cg_door_fails WHERE window_start < now() - interval '24 hours'`
	sqlPurgeFindLimits = `DELETE FROM cg_find_limits WHERE sent_at < now() - interval '1 hour'`
	sqlPurgeMailLog    = `DELETE FROM cg_mail_log WHERE sent_at < now() - interval '90 days'`
)

// purgeExpired deletes expired sessions, old lockout counters and old mail log
// rows. Each statement is idempotent; one failing does not stop the others.
func purgeExpired(sdk.CronEvent) error {
	for _, step := range []struct{ name, sql string }{
		{"sessions", sqlPurgeSessions}, {"door_fails", sqlPurgeFails}, {"find_limits", sqlPurgeFindLimits}, {"mail_log", sqlPurgeMailLog},
	} {
		if err := dbExec(step.sql); err != nil {
			_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "client-gallery expiry " + step.name + " failed: " + hostCode(err)}, nil)
		}
	}
	return nil
}
