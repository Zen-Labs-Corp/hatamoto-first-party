// Tests for the pure helpers of calendar.js. No dependencies: node calendar_test.js
"use strict";
const assert = require("assert");
const { monthDays, shiftMonth, daysLeft, cellLabel, cellIndex, queueFor, holdBody, closeBody } = require("./calendar.js");

assert.strictEqual(monthDays("2030-02").length, 28);
assert.strictEqual(monthDays("2032-02").length, 29);
assert.deepStrictEqual(monthDays("2030-04").slice(0, 2), ["2030-04-01", "2030-04-02"]);
assert.strictEqual(monthDays("2030-04")[29], "2030-04-30");
for (const bad of ["", "2030-13", "2030-00", "2030-1", "x"]) assert.deepStrictEqual(monthDays(bad), [], bad);

assert.strictEqual(shiftMonth("2030-12", 1), "2031-01");
assert.strictEqual(shiftMonth("2030-01", -1), "2029-12");
assert.strictEqual(shiftMonth("2030-05", 0), "2030-05");
assert.strictEqual(shiftMonth("nope", 1), "nope");

const now = Date.parse("2030-03-01T12:00:00Z");
assert.strictEqual(daysLeft("2030-03-04T12:00:00Z", now), 3);
assert.strictEqual(daysLeft("2030-03-04T13:00:00Z", now), 4);
assert.strictEqual(daysLeft("2030-02-01T00:00:00Z", now), 0);
assert.strictEqual(daysLeft("junk", now), 0);

assert.strictEqual(cellLabel(undefined), "");
assert.strictEqual(cellLabel({ state: "held", name: "Priya Shah", days_left: 3, queue: 1 }), "Priya Shah 3d +1 waiting");
assert.strictEqual(cellLabel({ state: "held", name: "", days_left: 0, queue: 0 }), "held 0d");
assert.strictEqual(cellLabel({ state: "booked", name: "Sam", queue: 0 }), "Sam (booked)");
assert.strictEqual(cellLabel({ state: "booked", name: "", queue: 2 }), "booked (booked) +2 waiting");
assert.strictEqual(cellLabel({ state: "closed" }), "closed");
assert.strictEqual(cellLabel({ state: "covered" }), "covered");

const cells = [{ resource: "hall", date: "2030-03-05", state: "held" }, { resource: "lawn", date: "2030-03-05", state: "covered" }];
const idx = cellIndex(cells);
assert.strictEqual(idx.get("hall|2030-03-05").state, "held");
assert.strictEqual(idx.get("bar|2030-03-05"), undefined);

const queue = [{ id: 1, resource: "hall", date: "2030-03-05" }, { id: 2, resource: "hall", date: "2030-03-06" }];
assert.deepStrictEqual(queueFor(queue, "hall", "2030-03-05").map((q) => q.id), [1]);
assert.deepStrictEqual(queueFor(null, "hall", "2030-03-05"), []);

assert.deepStrictEqual(holdBody("hall", "2030-03-05", "7"), { resource: "hall", date: "2030-03-05", request_id: 7 });
assert.deepStrictEqual(closeBody("", "2030-03-05"), { resource: "", date: "2030-03-05", label: "" });
console.log("calendar_test ok");
