// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

const {
  TABS, ROUTES, OWNER_ROUTES, routePath, clockToMin, minToClock, gridRows, dayRange, canWrite, shiftDate, dateLabel,
  itemLabel, hoursSummary, parseMoney, moneyText, parseCount,
} = require("./app.js");

assert.deepEqual(TABS, ["day", "team", "rooms", "services", "status"]);
assert.equal(Object.keys(ROUTES).length, 16);
assert.deepEqual(OWNER_ROUTES, ["staffSave", "hours", "resourceSave", "serviceSave"]);

// routePath
assert.deepEqual(routePath(ROUTES.blockDelete, { id: 3 }), ["POST", "/admin/blocks/3/delete"]);
assert.deepEqual(routePath(ROUTES.booking, { id: "a/b" }), ["GET", "/admin/bookings/a%2Fb"]);
assert.deepEqual(routePath(ROUTES.day, null), ["GET", "/admin/day"]);

// clock helpers
assert.equal(clockToMin("09:30"), 570);
assert.equal(clockToMin("24:00"), 1440);
assert.ok(Number.isNaN(clockToMin("9:30")));
assert.ok(Number.isNaN(clockToMin("")));
assert.equal(minToClock(570), "09:30");
for (const m of [0, 5, 545, 1435, 1440]) assert.equal(clockToMin(minToClock(m)), m);

// grid rows: 5 minutes per row from the day start
assert.equal(gridRows("10:00", "11:00", "08:00"), "25 / 37");
assert.equal(gridRows("08:00", "08:05", "08:00"), "1 / 2");
assert.equal(gridRows("23:00", "24:00", "20:00"), "37 / 49");

// day range
assert.deepEqual(dayRange([]), { start: "08:00", end: "20:00" });
assert.deepEqual(dayRange(undefined), { start: "08:00", end: "20:00" });
assert.deepEqual(dayRange([{ hours: [], items: [] }]), { start: "08:00", end: "20:00" });
assert.deepEqual(dayRange([{ hours: [{ start: "09:00", end: "13:00" }, { start: "13:30", end: "18:00" }], items: [] }]), { start: "09:00", end: "18:00" });
assert.deepEqual(dayRange([{ hours: [{ start: "09:00", end: "17:10" }], items: [{ start: "07:30", end: "08:00" }] }, { items: [{ start: "21:00", end: "24:00" }] }]),
  { start: "07:00", end: "24:00" });

// roles: owner writes everything, editor everything but the owner routes
for (const key of Object.keys(ROUTES)) assert.equal(canWrite("owner", key), true, key);
for (const key of OWNER_ROUTES) assert.equal(canWrite("editor", key), false, key);
assert.equal(canWrite("editor", "hours"), false);
assert.equal(canWrite("editor", "timeOff"), true);
assert.equal(canWrite("editor", "book"), true);
assert.equal(canWrite("editor", "block"), true);
assert.equal(canWrite("viewer", "book"), false);
assert.equal(canWrite(undefined, "book"), false);

// dates
assert.equal(shiftDate("2026-12-31", 1), "2027-01-01");
assert.equal(shiftDate("2027-03-01", -1), "2027-02-28");
assert.equal(shiftDate("2028-02-28", 1), "2028-02-29");
assert.equal(dateLabel("2026-12-11"), "Fri 11 Dec");

// item labels
assert.equal(itemLabel({ kind: "booking", label: "Ana", detail: "Blow-dry \u00b7 Room 1" }), "Ana \u00b7 Blow-dry \u00b7 Room 1");
assert.equal(itemLabel({ kind: "booking", label: "Ana", detail: "" }), "Ana");
assert.equal(itemLabel({ kind: "block", label: "Lunch" }), "Blocked: Lunch");
assert.equal(itemLabel({ kind: "block", label: "Blocked" }), "Blocked");
assert.equal(itemLabel({ kind: "block", label: "" }), "Blocked");
assert.equal(itemLabel({ kind: "time_off", label: "Off" }), "Off");
assert.equal(itemLabel({ kind: "hold", label: "Held" }), "Held");

// hours summary
assert.equal(hoursSummary([{ weekday: 2, start: "14:00", end: "18:00" }, { weekday: 2, start: "09:00", end: "13:00" }]),
  "Mon off | Tue 09:00-13:00, 14:00-18:00 | Wed off | Thu off | Fri off | Sat off | Sun off");

// money and counts
assert.equal(parseMoney("12.50"), 1250);
assert.equal(parseMoney("12,5"), 1250);
assert.equal(parseMoney("64"), 6400);
assert.equal(parseMoney(" "), null);
assert.ok(Number.isNaN(parseMoney("12.505")));
assert.ok(Number.isNaN(parseMoney("-1")));
assert.equal(moneyText(6400), "64.00");
assert.equal(moneyText(5), "0.05");
assert.equal(moneyText(null), "");
assert.equal(parseCount(""), null);
assert.equal(parseCount("15"), 15);
assert.ok(Number.isNaN(parseCount("1.5")));

console.log("ui/app_test.js ok");
