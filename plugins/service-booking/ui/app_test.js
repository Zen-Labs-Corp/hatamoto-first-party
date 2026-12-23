// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

// A minimal document: enough to build nodes and read them back.
class FakeNode {
  constructor(tag) { this.tagName = tag; this.children = []; this.dataset = {}; this.hidden = false; this.listeners = {}; }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  get textContentAll() {
    return [this.textContent || "", ...this.children.map((k) => (typeof k === "string" ? k : k.textContentAll))].join(" ");
  }
  find(pred) {
    const out = pred(this) ? [this] : [];
    for (const k of this.children) if (typeof k !== "string") out.push(...k.find(pred));
    return out;
  }
}
globalThis.document = { createElement: (tag) => new FakeNode(tag), querySelector: () => new FakeNode("div") };

const {
  TABS, ROUTES, OWNER_ROUTES, routePath, clockToMin, minToClock, gridRows, dayRange, canWrite, shiftDate, dateLabel,
  itemLabel, travelBars, hoursSummary, durationText, doesText, columnHead, parseMoney, moneyText, parseCount, paymentLine,
  paidText, paidForm, voucherButtons, deskActions, noShowChoice, noShowLabel, reveal, noShowMessage, bookingsCsvPath, recordLine, testText,
  state, voucherStatus, voucherTable, voucherLedger, voucherCsvRow, voucherCsvPath, sellResult, visitRules, staffRow, modeRules,
} = require("./app.js");

assert.deepEqual(TABS, ["desk", "clients", "day", "team", "rooms", "services", "status", "vouchers"]);
assert.equal(Object.keys(ROUTES).length, 34);
assert.deepEqual(OWNER_ROUTES, ["staffSave", "hours", "resourceSave", "serviceSave", "refund", "exportClients", "exportBookings", "vouchersCsv"]);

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
assert.equal(itemLabel({ kind: "booking", label: "Ana", detail: "Consult", mode: "video" }), "Ana \u00b7 Consult \u00b7 Video");
assert.equal(itemLabel({ kind: "booking", label: "Ana", detail: "Survey", window: "8-12", postcode: "KF1 4RD" }),
  "Ana \u00b7 8-12 \u00b7 KF1 4RD \u00b7 Survey");
const dayWin = { start: "08:00", end: "18:00" };
assert.deepEqual(travelBars({ start: "09:00", end: "10:00", buffer_after_minutes: 15, travel_minutes: 30 }, dayWin),
  [{ start: "08:30", end: "09:00" }, { start: "10:15", end: "10:45" }]);
assert.deepEqual(travelBars({ start: "08:10", end: "09:00", travel_minutes: 30 }, dayWin), [{ start: "08:00", end: "08:10" }, { start: "09:00", end: "09:30" }]);
assert.deepEqual(travelBars({ start: "17:45", end: "18:00", travel_minutes: 30 }, dayWin), [{ start: "17:15", end: "17:45" }]);
assert.deepEqual(travelBars({ start: "09:00", end: "10:00" }, dayWin), []);
assert.deepEqual(travelBars({ start: "09:00", end: "10:00", travel_minutes: 0 }, dayWin), []);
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

// Desk: what each visit offers
const NOW = Date.parse("2027-01-15T12:00:00Z");
const visit = (over) => ({ status: "confirmed", starts_at: "2027-01-15T10:00:00Z", is_test: false, refundable: false, fee: null, fee_state: null, ...over });
assert.deepEqual(deskActions(visit({}), "editor", NOW), ["arrived", "done", "paid", "noShow"]);
assert.deepEqual(deskActions(visit({ starts_at: "2027-01-15T15:00:00Z" }), "editor", NOW), ["arrived", "paid", "move", "cancel"]);
assert.deepEqual(deskActions(visit({ status: "arrived" }), "editor", NOW), ["done", "paid", "noShow"]);
assert.deepEqual(deskActions(visit({ status: "done" }), "editor", NOW), ["paid"]);
assert.deepEqual(deskActions(visit({ status: "no_show" }), "owner", NOW), []);
// a no-show with a chargeable agreed fee can be charged again, unless a fee is busy or settled
assert.deepEqual(deskActions(visit({ status: "no_show", fee: 2000 }), "editor", NOW), ["chargeFee"]);
assert.deepEqual(deskActions(visit({ status: "no_show", fee: 2000, fee_state: "declined" }), "editor", NOW), ["chargeFee"]);
for (const st of ["paid", "pending", "requires_action", "refund_due", "refund_failed", "refunded"]) {
  assert.deepEqual(deskActions(visit({ status: "no_show", fee: 2000, fee_state: st }), "owner", NOW), [], st);
}
assert.deepEqual(deskActions(visit({ status: "no_show", fee: 0 }), "owner", NOW), []);
assert.deepEqual(deskActions(visit({ status: "no_show", fee: 2000, is_test: true }), "owner", NOW), []);
assert.deepEqual(deskActions(visit({ status: "cancelled" }), "owner", NOW), []);
assert.ok(!deskActions(visit({ refundable: true }), "editor", NOW).includes("refund"));
assert.ok(deskActions(visit({ refundable: true }), "owner", NOW).includes("refund"));
assert.ok(!deskActions(visit({ refundable: false }), "owner", NOW).includes("refund"));
assert.deepEqual(deskActions(visit({ is_test: true, refundable: true }), "owner", NOW), ["arrived", "done", "noShow"]);

// no-show: the charge option needs an agreed fee and no live fee row
assert.deepEqual(noShowChoice(visit({})), { fee: null, canCharge: false });
assert.deepEqual(noShowChoice(visit({ fee: 2000 })), { fee: 2000, canCharge: true });
assert.deepEqual(noShowChoice(visit({ fee: 2000, fee_state: "declined" })), { fee: 2000, canCharge: true });
for (const st of ["paid", "pending", "requires_action", "refund_due", "refund_failed", "refunded"]) assert.equal(noShowChoice(visit({ fee: 2000, fee_state: st })).canCharge, false, st);
// The server's stale rule wins: a pending row nobody answered for is chargeable again, a live one is not.
assert.equal(noShowChoice(visit({ fee: 2000, fee_state: "pending", fee_chargeable: true })).canCharge, true);
assert.equal(noShowChoice(visit({ fee: 2000, fee_state: "pending", fee_chargeable: false })).canCharge, false);
assert.deepEqual(deskActions(visit({ status: "no_show", fee: 2000, fee_state: "pending", fee_chargeable: true }), "editor", NOW), ["chargeFee"]);
assert.equal(noShowChoice(visit({ fee: 0 })).canCharge, false);

// payment text, with the currency exponent (never a fixed x100)
const rows = [{ kind: "deposit", method: null, amount_cents: 2000, status: "paid" },
  { kind: "desk", method: "cash", amount_cents: 4550, status: "paid" }];
assert.equal(paidText(rows, 2), "Deposit 20.00, Cash 45.50");
assert.equal(paidText(rows, 0), "Deposit 2000, Cash 4550");
assert.equal(paidText(rows, 3), "Deposit 2.000, Cash 4.550");
assert.equal(paidText([{ kind: "card", method: null, amount_cents: 0, status: "saved" }], 2), "Card on file");
assert.equal(paidText([{ kind: "fee", method: null, amount_cents: 3000, status: "paid" }], 2), "No-show fee 30.00");
assert.equal(paidText([{ kind: "deposit", method: null, amount_cents: 2000, status: "refund_due" }], 2), "Deposit 20.00 (refund pending)");
assert.equal(paidText([{ kind: "deposit", method: null, amount_cents: 2000, status: "refunded" }], 2), "Deposit 20.00 (refunded)");
assert.equal(paidText([{ kind: "desk", method: "voucher", amount_cents: 500, status: "paid" }], 2), "Voucher 5.00");
assert.equal(paidText([], 2), "");
assert.equal(paidText(undefined, 2), "");

// no-show outcomes
assert.equal(noShowMessage("charged", 3000, 2), "Fee of 30.00 charged.");
assert.equal(noShowMessage("charged", 3000, 0), "Fee of 3000 charged.");
assert.equal(noShowMessage("link_sent", 3000, 2), "The bank asked the client to confirm. A payment link was emailed.");
assert.equal(noShowMessage("declined", 0, 2), "The card was declined. No fee was charged.");
assert.equal(noShowMessage("already", 0, 2), "A fee for this visit is already in progress, paid or refunded.");
assert.equal(noShowMessage("not_allowed", 0, 2), "No agreed fee or card on file. Marked as no-show.");
assert.equal(noShowMessage("not_configured", 0, 2), "Online payment is not set up. Marked as no-show.");
assert.equal(noShowMessage("unavailable", 0, 2), "Stripe did not answer. Marked as no-show; try the charge again later.");
assert.equal(noShowMessage("surprise", 0, 2), "Marked as no-show.");

// the export address names the day
assert.equal(bookingsCsvPath("2027-01-15"), "/api/v1/p/service-booking/admin/exports/bookings.csv?from=2027-01-15&to=2027-01-15");

// the No-show button names the fee only when it can be charged
assert.equal(noShowLabel(visit({})), "No-show");
assert.equal(noShowLabel(visit({ fee: 2000 })), "No-show (20.00 fee)");
assert.equal(noShowLabel(visit({ fee: 2000 }), 0), "No-show (2000 fee)");
assert.equal(noShowLabel(visit({ fee: 2000, fee_chargeable: false })), "No-show");

// reveal puts the box in the detail area, scrolls to it and focuses its first button
{
  const log = [];
  const btn = { focus: () => log.push("focus") };
  const box = { scrollIntoView: (o) => log.push(`scroll ${o.block}`), querySelector: (q) => (q === "button" ? btn : null) };
  const detail = { replaceChildren: (b) => log.push(b === box ? "place" : "wrong") };
  reveal(detail, box);
  assert.deepEqual(log, ["place", "scroll nearest", "focus"]);
}

// Clients: the record head and the test line
assert.equal(recordLine({ visits: 3, no_show_count: 1 }), "3 visits \u00b7 1 no-show");
assert.equal(recordLine({ visits: 1, no_show_count: 0 }), "1 visit \u00b7 0 no-shows");
assert.equal(recordLine({ visits: 0, no_show_count: 2 }), "0 visits \u00b7 2 no-shows");
assert.equal(testText({ service: "Patch test", tested_on: "2026-12-08", product_line: "permanent colour", result: "pass", by_staff: "Priya", valid_until: "2027-06-09" }, 2026),
  "Patch test 8 Dec, permanent colour line, clear, by Priya (valid until 9 Jun 2027)");
assert.equal(testText({ service: "Patch test", tested_on: "2026-12-08", product_line: "permanent colour", result: "fail", by_staff: "Priya", valid_until: "2027-06-09" }, 2026),
  "Patch test 8 Dec, permanent colour line, not clear, by Priya");
assert.equal(testText({ service: "Patch test", tested_on: "2026-12-08", product_line: "", result: "pass", by_staff: "", valid_until: "2027-06-09" }, 2026),
  "Patch test 8 Dec, clear (valid until 9 Jun 2027)");
assert.equal(testText({ service: "Patch test", tested_on: "2026-12-08", product_line: "Permanent colour line", result: "pass", by_staff: "", valid_until: "2026-12-20" }, 2026),
  "Patch test 8 Dec, Permanent colour line, clear (valid until 20 Dec)");
assert.equal(testText({ service: "Patch test", tested_on: "2026-12-08", product_line: "Permanent colour line", result: "fail", by_staff: "", valid_until: "" }, 2027),
  "Patch test 8 Dec 2026, Permanent colour line, not clear");

{
// vouchers: status words, the list, the ledger, the owner-only export
assert.equal(voucherStatus({ status: "active", balance: 5000, expires_on: "2027-06-01" }, "2027-01-01"), "active");
assert.equal(voucherStatus({ status: "active", balance: 0, expires_on: "2027-06-01" }, "2027-01-01"), "used");
assert.equal(voucherStatus({ status: "active", balance: 5000, expires_on: "2026-12-31" }, "2027-01-01"), "expired");
assert.equal(voucherStatus({ status: "active", balance: 5000, expires_on: "2027-01-01" }, "2027-01-01"), "active");
assert.equal(voucherStatus({ status: "void", balance: 5000, expires_on: "2099-01-01" }, "2027-01-01"), "void");
assert.equal(voucherStatus({ status: "pending", balance: 0, expires_on: "2099-01-01" }, "2027-01-01"), "unpaid");

state.today = "2027-01-01";
state.me = { role: "owner", currency_exp: 2 };
const none = voucherTable([], () => {}, () => {});
assert.equal(none.tagName, "p");
assert.match(none.textContent, /No vouchers found/);

const rows = [
  { id: 1, code: "GV-ABCD-EFGH", status: "active", amount: 5000, balance: 3000, to_name: "Cy", service_name: "", expires_on: "2031-12-31" },
  { id: 2, code: "GV-JJJJ-KKKK", status: "active", amount: 2500, balance: 0, to_name: "Di", service_name: "Cut", expires_on: "2031-12-31" },
];
const table = voucherTable(rows, () => {}, () => {});
const bodyRows = table.find((n) => n.tagName === "tr").slice(1);
assert.equal(bodyRows.length, 2);
const first = bodyRows[0].textContentAll;
assert.match(first, /GV-ABCD-EFGH/);
assert.match(first, /30\.00 \/ 50\.00/);
assert.match(first, /2031-12-31/);
const redeems = (row) => row.find((n) => n.tagName === "button" && n.textContent === "Redeem");
assert.equal(redeems(bodyRows[0]).length, 1, "an active voucher with a balance can be redeemed");
assert.equal(redeems(bodyRows[1]).length, 0, "a used voucher cannot");
assert.match(bodyRows[1].textContentAll, /Di \u00b7 Cut/);

assert.match(voucherLedger([{ created_at: "2027-01-01T10:30:00Z", reason: "redeem", delta: -2000, by_role: "editor" }]).textContentAll, /2027-01-01 10:30 \u00b7 redeem \u00b7 -20\.00 \u00b7 editor/);

state.me = { role: "owner" };
assert.equal(voucherCsvRow().hidden, false);
state.me = { role: "editor" };
assert.equal(voucherCsvRow().hidden, true, "the export control is hidden for an editor");
assert.equal(voucherCsvRow().dataset.owner, "1");
assert.equal(voucherCsvPath(), "/api/v1/p/service-booking/admin/exports/vouchers.csv");
state.me = null;

// a sold voucher shows its code; the printable address only for a web address,
// in a read-only field (the sandboxed frame cannot open a link)
const sold = sellResult({ code: "GV-ABCD-EFGH", view_url: "https://example.test/voucher?t=abc" });
assert.match(sold.textContentAll, /GV-ABCD-EFGH/);
assert.equal(sold.find((n) => n.tagName === "a").length, 0, "no anchor: the frame cannot open it");
const soldField = sold.find((n) => n.tagName === "input");
assert.equal(soldField.length, 1);
assert.equal(soldField[0].value, "https://example.test/voucher?t=abc");
assert.equal(soldField[0].readOnly, true);
assert.equal(sellResult({ code: "GV-ABCD-EFGH", view_url: "" }).find((n) => n.tagName === "input").length, 0);
assert.equal(sellResult({ code: "GV-ABCD-EFGH", view_url: "javascript:alert(1)" }).find((n) => n.tagName === "input").length, 0);
}


// The desk and a client record offer Redeem and Sell, which open the Vouchers tab.
{
  const labels = voucherButtons().map((b) => b.textContent);
  assert.deepEqual(labels, ["Redeem a voucher", "Sell a voucher"]);
  assert.ok(voucherButtons().every((b) => b.tagName === "button" && typeof b.listeners.click === "function"));
}

// Paying at the desk with a voucher asks for its code; the field shows only for that method.
{
  const form = paidForm({ id: 1, client: { name: "Ana" }, total_cents: 5000, paid_cents: 0 }, 2, new FakeNode("div"), () => {});
  const [field] = form.find((n) => n.tagName === "label" && n.textContentAll.includes("Voucher code"));
  assert.equal(field.hidden, true);
  const [method] = form.find((n) => n.tagName === "select");
  method.value = "voucher";
  method.listeners.change();
  assert.equal(field.hidden, false);
  method.value = "cash";
  method.listeners.change();
  assert.equal(field.hidden, true);
}

console.log("ui/app_test.js ok");

// visit rules in the service save payload
assert.deepEqual(visitRules("at_business", [{ label: "x", start: "08:00", end: "12:00" }]), { location: "at_business", arrival_windows: [] });
assert.deepEqual(visitRules("at_customer", [{ label: " Morning ", start: "08:00 ", end: "12:00" }]),
  { location: "at_customer", arrival_windows: [{ label: "Morning", start: "08:00", end: "12:00" }] });

// The video link is write-only: sent when typed or removed, absent otherwise.
assert.deepEqual(staffRow({ id: 3 }, "a@x.test", true, "", false), { id: 3, email: "a@x.test", bookable: true });
assert.deepEqual(staffRow({ id: 3 }, "a@x.test", true, "https://meet.example/r", false), { id: 3, email: "a@x.test", bookable: true, video_link: "https://meet.example/r" });
assert.deepEqual(staffRow({ id: 3 }, "", false, "https://meet.example/r", true), { id: 3, email: "", bookable: false, video_link: "" });

// A service save carries how it is held, the form slug and the prerequisite rule.
assert.deepEqual(modeRules("video", " first-visit ", "only_after"), { mode: "video", intake_form: "first-visit", requires_mode: "only_after" });
assert.deepEqual(modeRules("in_person", "", "offer"), { mode: "in_person", intake_form: "", requires_mode: "offer" });
