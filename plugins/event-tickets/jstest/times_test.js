// Run with: node jstest/times_test.js
// Runs ui/times.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");

class Node {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.handlers = {};
    this.hidden = false;
    this.disabled = false;
    this.value = "";
    this.checked = false;
    this.textContent = "";
    this.className = "";
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  click() { return this.handlers.click(); }
  all(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) if (c instanceof Node) c.all(pred, out);
    return out;
  }
}

// Every id the page looks up is made on first use.
const els = {};
globalThis.document = { querySelector: (s) => (els[s] ||= new Node(s)) };
const times = require("../ui/times.js");

const el = (tag, props = {}, ...kids) => {
  const n = Object.assign(new Node(tag), props);
  for (const k of kids) n.append(typeof k === "string" ? Object.assign(new Node("#text"), { textContent: k }) : k);
  return n;
};
const text = (n) => n.textContent || n.children.map((c) => (c instanceof Node ? text(c) : "")).join("");

// week arithmetic
assert.equal(times.weekStart("2027-04-10"), "2027-04-05");
assert.equal(times.weekStart("2027-04-05"), "2027-04-05");
assert.equal(times.weekStart("2027-04-11"), "2027-04-05");
assert.equal(times.shiftWeek("2027-04-05", 1), "2027-04-12");
assert.equal(times.shiftWeek("2027-04-05", -1), "2027-03-29");
assert.equal(times.weekLabel("2027-04-05"), "Week of 5 April");

// board cells
assert.equal(times.cellText({ time: "18:00", booked: 9, capacity: 14 }), "18:00 9/14");
assert.equal(times.flagText({ flag: "below_min" }), "below min");
assert.equal(times.flagText({ flag: "full" }), "full");
assert.equal(times.flagText({ flag: "closed" }), "closed");
assert.equal(times.flagText({ flag: "cancelled", left: 1 }), "cancelled · 1 left");
assert.equal(times.flagText({ flag: "cancelled", left: 0 }), "cancelled");
assert.equal(times.flagText({ flag: "" }), "");

(async () => {
  // open() renders one row per entry and a cell per time
  const calls = [];
  const board = {
    from: "2027-04-05", window_days: 180,
    days: ["Mon 5", "Tue 6", "Wed 7", "Thu 8", "Fri 9", "Sat 10", "Sun 11"].map((label, i) => ({ date: `2027-04-${String(5 + i).padStart(2, "0")}`, label })),
    entries: [{ id: "e1", name: "Harbour evening", weekly: "Daily 18:00" }, { id: "e2", name: "Market breakfast", weekly: "Daily 07:30" }],
    times: [
      { id: 1, entry: "e1", date: "2027-04-08", time: "18:00", booked: 2, capacity: 14, status: "open", flag: "below_min" },
      { id: 2, entry: "e2", date: "2027-04-08", time: "07:30", booked: 0, capacity: 8, status: "cancelled", flag: "cancelled", left: 1 },
    ],
  };
  times.init({
    el, say() {}, confirmButton() {}, editEntry() {}, openGuests() {}, isOwner: () => true,
    api: async (method, path, body, query) => { calls.push({ method, path, query }); return { ...board, from: query.from }; },
  });
  await times.open();
  assert.deepEqual([calls[0].method, calls[0].path, calls[0].query.entry], ["GET", "/admin/times", ""]);
  assert.match(calls[0].query.from, /^\d{4}-\d{2}-\d{2}$/);
  assert.equal(els["#tm-rows"].children.length, 2);
  assert.equal(els["#tm-board"].hidden, false);
  assert.match(els["#tm-week"].textContent, /^Week of \d+ \w+$/);
  assert.equal(els["#tm-entry"].children.length, 3, "All entries and the two entries");
  const row = els["#tm-rows"].children[0];
  assert.match(text(row), /Harbour evening/);
  assert.match(text(row), /18:00 2\/14/);
  assert.match(text(row), /below min/);
  assert.match(text(els["#tm-rows"].children[1]), /cancelled · 1 left/);
  assert.match(els["#tm-foot"].textContent, /180 days ahead/);

  // the week buttons reload the board
  const first = calls[0].query.from;
  await els["#tm-next"].click();
  assert.equal(calls.at(-1).query.from, times.shiftWeek(first, 1));
  await els["#tm-prev"].click();
  assert.equal(calls.at(-1).query.from, first);
  console.log("times_test: ok");
})();
