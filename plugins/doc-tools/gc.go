package main

import "hatamoto.dev/sdk"

const sqlGC = `DELETE FROM feedback WHERE created_at < now() - ($1 * interval '1 day')`

// runGC deletes the feedback older than the retention setting. A failure is
// logged and the next daily run tries again.
func runGC(sdk.CronEvent) error {
	cfg := loadConfig()
	n, err := dbExecN(sqlGC, cfg.retention)
	if err != nil {
		logf("warn", "gc failed: %v", err)
		return nil
	}
	logf("info", "gc removed %d feedback rows older than %d days", n, cfg.retention)
	return nil
}
