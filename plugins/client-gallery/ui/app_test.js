// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

globalThis.document = { createElement: () => ({}), querySelector: () => ({}) };
const { closesLabel, picksLabel, moveSet, closesFromMonths, statusLabel, previewAddress, sentLabel, picksTitle } = require("./app.js");

// closesLabel
assert.equal(closesLabel("", "2026-03-01"), "never");
assert.equal(closesLabel(null, "2026-03-01"), "never");
assert.equal(closesLabel("2026-03-01", "2026-03-01"), "today");
assert.equal(closesLabel("2026-03-02", "2026-03-01"), "in 1 day");
assert.equal(closesLabel("2026-03-14", "2026-03-01"), "in 13 days");
assert.equal(closesLabel("2026-03-15", "2026-03-01"), "2026-03-15");
assert.equal(closesLabel("2026-02-01", "2026-03-01"), "2026-02-01");
assert.equal(closesLabel("2026-03-05", "2026-02-27"), "in 6 days");

// picksLabel
assert.equal(picksLabel(3, 10), "3 sent");
assert.equal(picksLabel(0, 10), "none yet");
assert.equal(picksLabel(0, 0), "-");
assert.equal(picksLabel(2, 0), "2 sent");

// moveSet
assert.deepEqual(moveSet(["a", "b", "c"], 1, -1), ["b", "a", "c"]);
assert.deepEqual(moveSet(["a", "b", "c"], 1, 1), ["a", "c", "b"]);
assert.deepEqual(moveSet(["a", "b", "c"], 0, -1), ["a", "b", "c"]);
assert.deepEqual(moveSet(["a", "b", "c"], 2, 1), ["a", "b", "c"]);
const src = ["a", "b"];
moveSet(src, 0, 1);
assert.deepEqual(src, ["a", "b"]);

// closesFromMonths
assert.equal(closesFromMonths("2026-01-15", 0), "");
assert.equal(closesFromMonths("2026-01-15", 12), "2027-01-15");
assert.equal(closesFromMonths("2026-01-31", 1), "2026-02-28");
assert.equal(closesFromMonths("2024-01-31", 1), "2024-02-29");
assert.equal(closesFromMonths("2026-11-10", 3), "2027-02-10");
assert.equal(closesFromMonths("2026-01-01", 60), "2031-01-01");

assert.equal(statusLabel("setting_up"), "Setting up");

// previewAddress
assert.equal(previewAddress("/g/abc1234567", "ab"), "/g/abc1234567?preview=ab");
console.log("ok");

// sentLabel and picksTitle
const at = "2026-03-05T10:00:00Z";
const d = new Date(at);
const day = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
assert.equal(sentLabel(null), "No picks sent yet.");
assert.equal(sentLabel({ by: "Ana", count: 3, at, message: "Thanks" }), `Ana sent 3 picks on ${day}: "Thanks"`);
assert.equal(sentLabel({ by: "Ana", count: 1, at, message: "" }), `Ana sent 1 pick on ${day}.`);
assert.equal(sentLabel({ by: "", count: 2, at, message: "" }), `A visitor sent 2 picks on ${day}.`);
assert.equal(picksTitle({ title: "Wedding" }), "Picks: Wedding");
