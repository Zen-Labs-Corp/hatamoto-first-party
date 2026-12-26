// Run with: node ui/fixtures_test.js
// Checks the pure helpers of the Fixtures tab.
"use strict";
const assert = require("node:assert/strict");

const { batchMinutes, progressText, fixtureLine, previewSummary } = require("./fixtures.js");

assert.equal(batchMinutes(132), 3);
assert.equal(batchMinutes(45), 1);
assert.equal(batchMinutes(46), 2);
assert.equal(batchMinutes(0), 0);

assert.equal(progressText({ status: "running", done: 30, total: 132, failed: 0 }), "30 of 132 written");
assert.equal(progressText({ status: "running", done: 30, total: 132, failed: 2 }), "30 of 132 written, 2 failed");
assert.equal(progressText({ status: "done", done: 132, total: 132, failed: 0 }), "132 of 132 written. Finished.");
assert.equal(progressText({ status: "done", done: 130, total: 132, failed: 2 }), "130 of 132 written, 2 failed. Finished.");

assert.equal(fixtureLine({ home: { id: 1, name: "Reds" }, away: { id: 2, name: "Blues" } }), "Reds v Blues");

const preview = {
  sides: 11, matches: 110,
  rounds: [{ round: 1, matches: [], bye: "Greens" }, { round: 2, matches: [], bye: "" }, { round: 3, matches: [], bye: "Reds" }],
};
const sum = previewSummary(preview);
assert.equal(sum.byes, 2);
assert.equal(sum.rounds, 3);
assert.equal(sum.matches, 110);
assert.equal(sum.text, "110 matches. Each becomes a match page, created in batches over about 3 minutes.");
assert.equal(previewSummary({ matches: 132, rounds: [] }).byes, 0);
console.log("ok");
