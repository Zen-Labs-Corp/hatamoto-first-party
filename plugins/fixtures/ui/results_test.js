// Run with: node ui/results_test.js
"use strict";
const assert = require("node:assert/strict");

const { rowLabel, resultBody, canResend, intOrNull } = require("./results.js");

const awaiting = { id: 1, kickoff: "2026-12-14T10:30:00Z", home: "Home FC", away: "Away Town", state: "scheduled", state_reason: null, off_reason: null, home_email: true, away_email: false };
const day = (iso) => `at ${iso}`;
assert.deepEqual(rowLabel(awaiting, "UTC", day), { when: "at 2026-12-14T10:30:00Z", match: "Home FC v Away Town", status: "awaiting score", note: "" });
assert.deepEqual(rowLabel({ ...awaiting, state: "postponed", state_reason: "waterlogged" }, "UTC", day).status, "postponed · waterlogged");
assert.equal(rowLabel({ ...awaiting, state: "postponed", state_reason: null }, "UTC", day).status, "postponed");
assert.equal(rowLabel({ ...awaiting, off_reason: "pitch flooded" }, "UTC", day).note, "reported not played: pitch flooded");

assert.equal(canResend(awaiting), true);
assert.equal(canResend({ ...awaiting, home_email: false }), false);
assert.equal(canResend({ ...awaiting, away_email: true, home_email: false }), true);
assert.equal(canResend({ ...awaiting, state: "postponed" }), false);

assert.equal(intOrNull(""), null);
assert.equal(intOrNull("2"), 2);
assert.equal(intOrNull("1.5"), null);

// numeric score: the text and outcome are not sent
assert.deepEqual(resultBody({ state: "played", home: "2", away: "1", text: "ignored", outcome: "away", report: "Good game" }), {
  state: "played", home_score: 2, away_score: 1, score_text: "", outcome: "", forfeit: "", home_bonus: 0, away_bonus: 0, report_line: "Good game",
});
// text score with who won: no numbers
const text = resultBody({ state: "played", text: " 3-1 aet ", outcome: "home" });
assert.equal(text.home_score, null);
assert.equal(text.away_score, null);
assert.equal(text.score_text, "3-1 aet");
assert.equal(text.outcome, "home");
// one score only is sent as it is; the server refuses it
assert.equal(resultBody({ state: "played", home: "1", away: "" }).away_score, null);
// bonus and forfeit
const bonus = resultBody({ state: "played", home: "1", away: "0", homeBonus: "2", awayBonus: "", forfeit: "away" });
assert.equal(bonus.home_bonus, 2);
assert.equal(bonus.away_bonus, 0);
assert.equal(bonus.forfeit, "away");
// other states
assert.deepEqual(resultBody({ state: "postponed", reason: "waterlogged", kickoff: "" }), { state: "postponed", reason: "waterlogged", kickoff: "" });
assert.equal(resultBody({ state: "scheduled", kickoff: "2026-12-20T14:00" }).kickoff, new Date("2026-12-20T14:00").toISOString());
console.log("ok");
