// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

const {
  TABS, ROUTES, OWNER_ROUTES, routePath, clockToMin, minToClock, gridRows, dayRange, canWrite, shiftDate, dateLabel,
  itemLabel, hoursSummary, durationText, doesText, columnHead, parseMoney, moneyText, parseCount, paymentLine,
} = require("./app.js");

assert.deepEqual(TABS, ["day", "team", "rooms", "services", "status"]);
assert.equal(Object.keys(ROUTES).length, 30);
assert.deepEqual(OWNER_ROUTES, ["staffSave", "hours", "resourceSave", "serviceSave", "refund", "exportClients", "exportBookings"]);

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
  "Mon off | Tue 09:00-18:00, break 13:00-14:00 | Wed-Sun off");
const week = [];
for (let d = 2; d <= 6; d++) week.push({ weekday: d, start: "09:00", end: "13:00" }, { weekday: d, start: "13:30", end: "18:00" });
assert.equal(hoursSummary(week), "Mon off | Tue-Sat 09:00-18:00, break 13:00-13:30 | Sun off");
assert.equal(hoursSummary([{ weekday: 1, start: "09:00", end: "17:00" }, { weekday: 2, start: "09:00", end: "17:00" }, { weekday: 3, start: "10:00", end: "17:00" }]),
  "Mon-Tue 09:00-17:00 | Wed 10:00-17:00 | Thu-Sun off");
assert.equal(hoursSummary([]), "Mon-Sun off");
assert.equal(hoursSummary([{ weekday: 1, start: "08:00", end: "10:00" }, { weekday: 1, start: "11:00", end: "12:00" }, { weekday: 1, start: "13:00", end: "14:00" }]),
  "Mon 08:00-10:00, 11:00-12:00, 13:00-14:00 | Tue-Sun off");

// durations and the Does line
assert.equal(durationText(45), "45 min");
assert.equal(durationText(60), "1 h");
assert.equal(durationText(90), "1 h 30");
assert.equal(durationText(125), "2 h 05");
assert.equal(doesText({ name: "Root colour", duration_minutes: 90, price_cents: 6800, price_is_own: false, buffer_after_minutes: 15 }),
  "Root colour 1 h 30 (+15 min buffer) from 68.00");
assert.equal(doesText({ name: "Cut", duration_minutes: 60, price_cents: 6400, price_is_own: true, buffer_after_minutes: 0 }), "Cut 1 h at 64.00");
assert.equal(doesText({ name: "Cut", duration_minutes: 45, price_cents: null }), "Cut 45 min");

// day column heads
assert.equal(columnHead({ name: "Priya", hours: [{ start: "09:00", end: "18:00" }] }), "Priya");
assert.equal(columnHead({ name: "Mia", hours: [] }), "Mia (Off)");
assert.equal(columnHead({ name: "Sam" }), "Sam (Off)");
assert.equal(columnHead({ name: "Room 1", isRoom: true }), "Room 1");
assert.equal(columnHead({ name: "Lee", inactive: true, hours: [] }), "Lee (not bookable, Off)");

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
// the currency exponent: JPY 0, EUR 2, KWD 3
assert.equal(parseMoney("5000", 0), 5000);
assert.ok(Number.isNaN(parseMoney("50.5", 0)));
assert.equal(moneyText(5000, 0), "5000");
assert.equal(parseMoney("68.50", 2), 6850);
assert.equal(moneyText(6850, 2), "68.50");
assert.equal(parseMoney("12.125", 3), 12125);
assert.equal(parseMoney("12.5", 3), 12500);
assert.equal(parseMoney("12", 3), 12000);
assert.ok(Number.isNaN(parseMoney("12.1255", 3)));
assert.equal(moneyText(12125, 3), "12.125");
assert.equal(moneyText(5, 3), "0.005");
assert.equal(doesText({ name: "Cut", duration_minutes: 60, price_cents: 5000 }, 0), "Cut 1 h from 5000");
assert.equal(parseCount(""), null);
assert.equal(parseCount("15"), 15);
assert.ok(Number.isNaN(parseCount("1.5")));


// Status: the online payment line reads the booleans only
assert.equal(paymentLine({ stripe_ready: true, test_mode: true }), "Online payment: Stripe test mode");
assert.equal(paymentLine({ stripe_ready: true, test_mode: false }), "Online payment: Stripe live mode");
assert.equal(paymentLine({ stripe_ready: false, test_mode: false }), "Online payment: not set up");
assert.equal(paymentLine(undefined), "Online payment: not set up");

console.log("ui/app_test.js ok");
