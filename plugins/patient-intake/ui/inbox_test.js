// Run with: node ui/inbox_test.js
"use strict";
const assert = require("node:assert/strict");
const { printParts, exportBoxes, dayShift, dayTitle, statusText, bornText, INBOX_STRINGS } = require("./inbox.js");

assert.equal(dayShift("2027-01-14", -1), "2027-01-13");
assert.equal(dayShift("2027-01-14", 1), "2027-01-15");
assert.equal(dayShift("2027-03-01", -1), "2027-02-28");
assert.equal(dayShift("2028-03-01", -1), "2028-02-29");
assert.equal(dayShift("2027-12-31", 1), "2028-01-01");
assert.equal(dayShift("2027-01-01", -1), "2026-12-31");

assert.equal(dayTitle("2027-01-14"), "Thursday 14 January");
assert.equal(dayTitle("2027-12-05"), "Sunday 5 December");

assert.equal(statusText({ kind: "unchanged", status: "done" }), "no changes");
assert.equal(statusText({ kind: "full", status: "started", flags: 3 }), "started");
assert.equal(statusText({ kind: "full", status: "done", flags: 2 }), "2 flags");
assert.equal(statusText({ kind: "full", status: "done", flags: 1 }), "1 flag");
assert.equal(statusText({ kind: "full", status: "reviewed", flags: 0 }), "reviewed");
assert.equal(statusText({ kind: "full", status: "reviewed" }), "reviewed");
assert.equal(statusText({ kind: "full", status: "done" }), "done");
assert.equal(statusText({ kind: "full", status: "done", flags: 0 }), "done");

assert.equal(bornText("1988-03-04"), "04/03/1988");
assert.equal(bornText(""), "");
assert.equal(bornText(undefined), "");

assert.equal(INBOX_STRINGS.count(1), "1 appointment with a form");
assert.equal(INBOX_STRINGS.count(2), "2 appointments with a form");
// printParts on a minimal fake tree
const node = (tagName, cls, ...kids) => ({ nodeType: 1, tagName, childNodes: kids, getAttribute: (k) => (k === "class" ? cls : null) });
const txt = (textContent) => ({ nodeType: 3, textContent });
const doc = { querySelector: (sel) => (sel === "main" ? node("MAIN", "", node("H1", "", txt("Title")),
  node("SCRIPT", "", txt("alert(1)")), node("STYLE", "", txt("x")), node("A", "", txt("link")),
  node("P", "k", node("STRONG", "", txt("Bold")), txt(" plain"))) : null) };
assert.deepEqual(printParts(doc), [
  { tag: "H1", kids: [{ tag: "#text", kids: "Title", cls: "" }], cls: "" },
  { tag: "P", kids: [{ tag: "STRONG", kids: [{ tag: "#text", kids: "Bold", cls: "" }], cls: "" }, { tag: "#text", kids: " plain", cls: "" }], cls: "k" },
]);
assert.deepEqual(printParts({ querySelector: () => null }), []);

// exportBoxes: readable text first, JSON round-trips
const exp = { person: { id: 1 }, responses: [{ form: "Intake" }] };
const boxes = exportBoxes({ text: "readable", export: exp });
assert.equal(boxes[0], "readable");
assert.deepEqual(JSON.parse(boxes[1]), exp);
console.log("inbox_test ok");
