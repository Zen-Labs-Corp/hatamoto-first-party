// Run with: node ui/fixtures_test.js
// Checks the pure helpers of the Fixtures tab.
"use strict";
const assert = require("node:assert/strict");

const { runningJobID, pollJob, retryDelay, whileBusy, batchMinutes, progressText, fixtureLine, previewSummary } = require("./fixtures.js");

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

assert.deepEqual([1, 2, 3, 4, 5, 9].map(retryDelay), [5000, 10000, 20000, 40000, 60000, 60000]);

// On page load the status reply names the unfinished job to resume.
assert.equal(runningJobID({ running_jobs: [{ id: 7, kind: "generate" }, { id: 9 }] }), 7);
assert.equal(runningJobID({ running_jobs: [] }), 0);
assert.equal(runningJobID({}), 0);
assert.equal(runningJobID(null), 0);

// A failed poll does not stop the polling: it says "reconnecting", backs off
// and carries on until the job is done (the server restarted mid-job).
(async () => {
  const replies = [{ status: "running", done: 60 }, new Error("Failed to fetch"), new Error("Failed to fetch"), { status: "running", done: 75 }, { status: "done", done: 132 }];
  const waits = [], shown = [], retries = [];
  const last = await pollJob({
    get: async () => { const r = replies.shift(); if (r instanceof Error) throw r; return r; },
    show: (j) => shown.push(j.done),
    reconnecting: (n) => retries.push(n),
    alive: () => true,
    sleep: async (ms) => { waits.push(ms); },
  }, 0);
  assert.equal(last.status, "done");
  assert.deepEqual(shown, [60, 75, 132]);
  assert.deepEqual(retries, [1, 2]);
  assert.deepEqual(waits, [0, 20000, 5000, 10000, 20000]);
  // A panel that is gone ends the polling without another request.
  let gets = 0;
  assert.equal(await pollJob({ get: async () => { gets++; return {}; }, show() {}, reconnecting() {}, alive: () => false, sleep: async () => {} }), undefined);
  assert.equal(gets, 0);
})().then(() => console.log("poll ok"));

// A second click while the request runs must not send a second request.
(async () => {
  let calls = 0, release;
  const btn = { disabled: false };
  const click = whileBusy(btn, () => { calls++; return new Promise((r) => { release = r; }); });
  const first = click();
  assert.equal(btn.disabled, true);
  await click();
  assert.equal(calls, 1);
  release();
  await first;
  assert.equal(btn.disabled, false);
  await (async () => { const p = click(); release(); await p; })();
  assert.equal(calls, 2);
  console.log("ok");
})();

