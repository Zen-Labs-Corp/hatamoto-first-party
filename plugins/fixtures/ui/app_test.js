// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

const { startPage, isOwner, dateLabel, stateLabel, syncLabel, TABS } = require("./app.js");

assert.deepEqual(TABS, ["fixtures", "results", "competitions", "sides", "tables"]);

assert.equal(dateLabel("2026-12-13T14:00:00Z", "Europe/London"), "Sun 13 Dec 14:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", "Europe/London"), "Sat 11 Jul 14:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", "UTC"), "Sat 11 Jul 13:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", ""), "Sat 11 Jul 13:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", "Not/AZone"), "Sat 11 Jul 13:00");
assert.equal(dateLabel("nope", "UTC"), "");
assert.equal(dateLabel("2026-07-11T23:30:00Z", "Europe/London"), "Sun 12 Jul 00:30");

assert.equal(stateLabel("scheduled", ""), "scheduled");
assert.equal(stateLabel("postponed", "waterlogged"), "postponed · waterlogged");
assert.equal(stateLabel("postponed", null), "postponed");
assert.equal(stateLabel("scheduled", "ignored"), "scheduled");

assert.equal(syncLabel("none", null), "");
assert.equal(syncLabel("", null), "");
assert.equal(syncLabel("create", null), "pending");
assert.equal(syncLabel("update", null), "pending");
assert.equal(syncLabel("error", "rate_limited"), "not written: rate_limited");

assert.equal(isOwner({ role: "owner" }), true);
assert.equal(isOwner({ role: "editor" }), false);
assert.equal(isOwner(null), false);

// The race: the page script runs before the bridge greeting. The first call
// must wait for it; a start that hangs or fails is retried, then reported.
(async () => {
  let greeted = false, calls = 0;
  const ok = await startPage({
    ready: () => new Promise((r) => setTimeout(() => { greeted = true; r(); }, 20)),
    boot: async () => { calls++; assert.equal(greeted, true, "called the plugin before the greeting"); },
    sleep: async () => {}, fail: () => assert.fail("no failure expected"),
  });
  assert.equal(ok, true);
  assert.equal(calls, 1);

  // A first call the host dropped (it never answers) times out and is retried.
  let boots = 0;
  const ok2 = await startPage({
    ready: async () => {},
    boot: () => (++boots === 1 ? new Promise(() => {}) : Promise.resolve()),
    sleep: async () => {}, fail: () => assert.fail("no failure expected"),
  }, 3, 30);
  assert.equal(ok2, true);
  assert.equal(boots, 2);

  // Never up: an error is shown, not a blank page.
  let msg = "";
  const ok3 = await startPage({ ready: () => new Promise(() => {}), boot: async () => {}, sleep: async () => {}, fail: (m) => { msg = m; } }, 2, 20);
  assert.equal(ok3, false);
  assert.equal(msg, "The page did not load.");
  console.log("ok");
})();
