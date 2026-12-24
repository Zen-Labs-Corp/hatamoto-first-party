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
const els = new Proxy({}, { get: (all, s) => (all[s] ||= new Node(s)) });
globalThis.document = { querySelector: (s) => els[s] };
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
assert.equal(times.flagText({ flag: "cancelled", left: 0, reason: "storm" }), "cancelled · storm");
assert.equal(times.flagText({ flag: "cancelled", left: 2, reason: "storm" }), "cancelled · storm · 2 left");
assert.equal(times.flagText({ flag: "" }), "");

(async () => {
  // open() renders one row per entry and a cell per time
  const calls = [];
  let extra = {};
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
    api: async (method, path, body, query) => { calls.push({ method, path, query }); return { ...board, ...extra, from: query.from }; },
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

  // the keys notice shows only while client.key is known to be missing
  assert.equal(els["#tm-keys"].hidden, true, "no hold_keys answer: hidden");
  extra = { hold_keys: false };
  await times.open();
  assert.equal(els["#tm-keys"].hidden, false);
  extra = { hold_keys: true };
  await times.open();
  assert.equal(els["#tm-keys"].hidden, true);
  extra = {};

  // the week buttons reload the board
  const first = calls[0].query.from;
  await els["#tm-next"].click();
  assert.equal(calls.at(-1).query.from, times.shiftWeek(first, 1));
  await els["#tm-prev"].click();
  assert.equal(calls.at(-1).query.from, first);

  // the cancel sentence: counts, the money and the providers (owner only)
  const money = (cents, cur) => `${cur === "EUR" ? "€" : ""}${(cents / 100).toFixed(2)}`;
  assert.equal(
    times.cancelText({ bookings: 2, guests: 3, refund_cents: 8300, currency: "EUR", providers: ["stripe"] }, money),
    "2 bookings, 3 guests. Each gets a mail with your reason and a link to pick another time, and a full refund of €83.00 in total through Stripe. This cannot be undone.");
  assert.match(times.cancelText({ bookings: 1, guests: 1, refund_cents: 500, currency: "EUR", providers: ["stripe", "paypal"] }, money), /^1 booking, 1 guest\..*through PayPal and Stripe\./);
  assert.equal(times.cancelText({ bookings: 0, guests: 0, refund_cents: 0, providers: [] }, money),
    "0 bookings, 0 guests. Each gets a mail with your reason and a link to pick another time. This cannot be undone.");

  // detail: an owner gets the cancel box, an editor does not (and never sees money)
  const detail = (extra) => ({
    id: 5, entry: { id: "e1", name: "Harbour evening" }, label: "Thu 8 Apr 2027, 18:00", booked: 2, capacity: 14, status: "open", min_guests: 4,
    decide_at_label: "Wed 7 Apr 2027, 18:00", bookings: 2, guests: 3, left: 0, cancel_reason: "", ...extra,
  });
  const posts = [];
  const notices = [];
  const buttons = [];
  let reply = { ...detail({ refund_cents: 8300, currency: "EUR", providers: ["stripe"] }) };
  let owner = true;
  const guests = [];
  times.init({
    el, say: (m, bad) => notices.push([m, bad]), editEntry() {}, openGuests: (e, s) => guests.push([e, s]), isOwner: () => owner, formatMoney: money,
    confirmButton: (label, armed, hint, act) => { const b = el("button", { textContent: label }); b.act = act; b.hint = hint; b.armed = armed; buttons.push(b); return b; },
    api: async (method, path, body) => {
      if (method === "POST") { posts.push({ path, body }); return path.endsWith("/cancel") ? { ok: true, already: posts.filter((p) => p.path.endsWith("/cancel")).length > 1 } : { ok: true }; }
      return path.startsWith("/admin/times/") ? reply : { ...board, from: "2027-04-05" };
    },
  });
  await times.showTime(5);
  assert.equal(els["#tm-d-title"].textContent, "Thu 8 Apr 2027, 18:00 · Harbour evening");
  assert.equal(els["#tm-d-facts"].textContent, "2 of 14 booked · minimum 4 · decision time Wed 7 Apr 2027, 18:00");
  assert.equal(els["#tm-d-guests"].textContent, "Guest list (2)");
  assert.equal(els["#tm-d-close"].textContent, "Close sales");
  assert.equal(els["#tm-d-cancel"].hidden, false);
  assert.equal(els["#tm-d-reason"].value, "Too few guests for this time. Sorry about that.");
  assert.match(els["#tm-d-cancel-text"].textContent, /€83\.00 in total through Stripe/);
  const cancel = buttons.at(-1);
  assert.equal(cancel.textContent, "Cancel this time");
  assert.equal(cancel.armed, "Cancel and refund");
  assert.equal(cancel.hint, "", "the sentence is in the panel, not repeated in the top notice");
  const keepIt = els["#tm-d-cancel-act"].children.at(-1);
  assert.equal(keepIt.textContent, "Keep it");
  keepIt.click();
  assert.equal(els["#tm-d-cancel"].hidden, true, "Keep it closes the panel");
  els["#tm-d-cancel"].hidden = false;

  // guest list, close, size
  els["#tm-d-guests"].click();
  assert.deepEqual(guests, [["e1", 5]]);
  await els["#tm-d-close"].click();
  assert.deepEqual(posts.at(-1), { path: "/admin/times/5", body: { status: "closed" } });
  els["#tm-d-cap"].value = "20";
  await els["#tm-d-size"].click();
  assert.deepEqual(posts.at(-1), { path: "/admin/times/5", body: { capacity: 20 } });

  // the cancel posts the reason; a second submit shows the already notice
  els["#tm-d-reason"].value = "Storm warning";
  await cancel.act();
  assert.deepEqual(posts.at(-1), { path: "/admin/times/5/cancel", body: { reason: "Storm warning" } });
  await cancel.act();
  assert.deepEqual(notices.filter(([m]) => m === "This time was already cancelled.").length, 1);

  // a server refusal (size below booked) shows the server text as an error
  times.init({
    el, say: (m, bad) => notices.push([m, bad]), editEntry() {}, openGuests() {}, isOwner: () => true, formatMoney: money, confirmButton: () => el("button"),
    api: async (method, path) => { if (method === "POST") throw new Error("3 places are booked; the size cannot be below that"); return reply; },
  });
  await els["#tm-d-size"].click();
  assert.deepEqual(notices.at(-1), ["3 places are booked; the size cannot be below that", true]);

  // an editor sees no cancel box and no money: the reply has none
  owner = false;
  times.init({
    el, say() {}, editEntry() {}, openGuests() {}, isOwner: () => owner, formatMoney: money, confirmButton: () => el("button"),
    api: async () => detail({}),
  });
  els["#tm-d-cancel"].hidden = false;
  await times.showTime(5);
  assert.equal(els["#tm-d-cancel"].hidden, true);

  // a cancelled time shows the reason and what is left to refund, and no actions
  times.init({
    el, say() {}, editEntry() {}, openGuests() {}, isOwner: () => true, formatMoney: money, confirmButton: () => el("button"),
    api: async () => detail({ status: "cancelled", cancel_reason: "Storm", left: 1, refund_cents: 100, providers: ["stripe"] }),
  });
  await times.showTime(5);
  assert.equal(els["#tm-d-cancelled"].textContent, "Cancelled · Storm · 1 left to refund");
  assert.equal(els["#tm-d-actions"].hidden, true);
  assert.equal(els["#tm-d-cancel"].hidden, true);

  // times of day: "18:00, Sat 10:00"
  assert.deepEqual(JSON.parse(JSON.stringify(times.parseTimes("18:00, Sat 10:00"))), [{ at: "18:00" }, { at: "10:00", weekdays: [6] }]);
  assert.deepEqual(JSON.parse(JSON.stringify(times.parseTimes("sat/sun 09:30"))), [{ at: "09:30", weekdays: [6, 7] }]);
  assert.ok(times.parseTimes("25:00").error);
  assert.ok(times.parseTimes("Sat").error);
  assert.ok(times.parseTimes("Xyz 10:00").error);
  assert.ok(times.parseTimes("").error);
  assert.equal(times.timesText([{ at: "18:00" }, { at: "10:00", weekdays: [6] }]), "18:00, Sat 10:00");
  assert.deepEqual(times.parseDates("2027-04-18, 2027-05-01"), ["2027-04-18", "2027-05-01"]);
  assert.deepEqual(times.parseDates(""), []);
  assert.ok(times.parseDates("18 April").error);

  // the zone starts as the schedule's own, else the browser's
  assert.equal(times.zoneFor({ time_zone: "Europe/Lisbon" }, "Asia/Tokyo"), "Europe/Lisbon");
  assert.equal(times.zoneFor({}, "Asia/Tokyo"), "Asia/Tokyo");

  // the schedule body, and what it refuses
  const form = {
    id: 0, entry: "e1", starts_on: "2027-04-01", ends_on: "2027-10-31", days: [true, true, true, true, true, true, true], times: "18:00, Sat 10:00",
    minutes: "120", capacity: "14", min_guests: "4", decide_hours: "24", notice_hours: "2", min_party: "1", max_party: "10", closed: "2027-04-18, 2027-05-01", time_zone: "Europe/Lisbon",
  };
  assert.deepEqual(JSON.parse(JSON.stringify(times.scheduleRequest(form))), {
    id: 0, entry: "e1", starts_on: "2027-04-01", ends_on: "2027-10-31", weekdays: [1, 2, 3, 4, 5, 6, 7], times: [{ at: "18:00" }, { at: "10:00", weekdays: [6] }],
    duration_minutes: 120, capacity: 14, closed_dates: ["2027-04-18", "2027-05-01"], time_zone: "Europe/Lisbon", notice_hours: 2, min_party: 1, max_party: 10, min_guests: 4, decide_hours: 24,
  });
  const open = times.scheduleRequest({ ...form, ends_on: "", min_guests: "", max_party: "", closed: "" });
  assert.equal(open.ends_on, "");
  assert.equal(open.min_guests, null);
  assert.equal(open.decide_hours, null, "no minimum, no decision time");
  assert.equal(open.max_party, null);
  assert.deepEqual(open.closed_dates, []);
  assert.ok(times.scheduleRequest({ ...form, days: [false, false, false, false, false, false, false] }).error);
  assert.ok(times.scheduleRequest({ ...form, times: "late" }).error);
  assert.ok(times.scheduleRequest({ ...form, min_guests: "15" }).error, "minimum above the places");
  assert.ok(times.scheduleRequest({ ...form, starts_on: "April" }).error);
  assert.ok(times.scheduleRequest({ ...form, time_zone: " " }).error);
  assert.ok(times.scheduleRequest({ ...form, max_party: "0" }).error);

  // the editor: a new schedule is prefilled, a save sends the body and lists the times that need the owner
  const sched = { id: 7, entry: "e1", starts_on: "2027-04-01", ends_on: "", weekdays: [1, 2], times: [{ at: "18:00" }], duration_minutes: 90, capacity: 12, closed_dates: [], time_zone: "", notice_hours: 0, min_party: 1, max_party: null, min_guests: null, decide_hours: null };
  const sent = [];
  const said = [];
  times.init({
    el, say: (m, bad) => said.push([m, bad]), editEntry: (id) => said.push(["edit", id]), openGuests() {}, isOwner: () => true, formatMoney: money, confirmButton: () => el("button"),
    api: async (method, path, body, query) => {
      if (method === "POST" && path === "/admin/schedules") { sent.push(body); return { ok: true, id: 7, schedules: [{ ...sched, ...body, id: 7 }], needs_you: [{ id: 3, label: "Thu 8 Apr 2027, 10:00", booked: 3, schedule_id: 7 }] }; }
      if (path === "/admin/schedules") return { entry: { id: "e1", name: "Harbour evening" }, schedules: [sched], needs_you: [], window_days: 180 };
      return { ...board, from: query.from };
    },
  });
  await times.open();
  els["#tm-entry"].value = "e1";
  await els["#tm-entry"].handlers.change();
  assert.equal(els["#tm-edit-sched"].hidden, false);
  await els["#tm-edit-sched"].click();
  assert.equal(els["#tm-s-title"].textContent, "Schedule · Harbour evening");
  assert.equal(els["#tm-s-times"].value, "18:00");
  assert.equal(els["#tm-s-minutes"].value, "90");
  assert.match(els["#tm-s-zone"].value, /\S/, "the browser zone fills an empty one");
  assert.equal(els["#tm-s-decide"].value, "24");
  assert.deepEqual(els["#tm-s-days"].children.map((l) => l.children[0].checked), [true, true, false, false, false, false, false]);
  els["#tm-s-times"].value = "18:00, Sat 10:00";
  els["#tm-s-zone"].value = "Europe/Lisbon";
  await els["#tm-s-save"].click();
  assert.equal(sent[0].id, 7);
  assert.equal(sent[0].entry, "e1");
  assert.deepEqual(JSON.parse(JSON.stringify(sent[0].times)), [{ at: "18:00" }, { at: "10:00", weekdays: [6] }]);
  assert.equal(els["#tm-s-needs"].children.length, 1);
  assert.equal(els["#tm-s-needs"].children[0].textContent, "Thu 8 Apr 2027, 10:00 · 3 booked · no longer in the schedule");
  assert.equal(els["#tm-s-needs-title"].hidden, false);
  assert.deepEqual(said.at(-1), ["Saved. Times without bookings were remade; times with bookings are kept.", undefined]);
  // a mistake is shown and nothing is sent
  els["#tm-s-times"].value = "late";
  await els["#tm-s-save"].click();
  assert.equal(sent.length, 1);
  assert.equal(said.at(-1)[1], true);
  els["#tm-s-prices"].click();
  assert.deepEqual(said.at(-1), ["edit", "e1"]);

  // the picker lists entries of a type and opens the editor for an unscheduled one
  els["#tm-p-type"].value = "page";
  els["#tm-p-q"].value = "harbour";
  const pickCalls = [];
  times.init({
    el, say() {}, editEntry() {}, openGuests() {}, isOwner: () => true, formatMoney: money, confirmButton: () => el("button"),
    api: async (method, path, body, query) => {
      pickCalls.push(query);
      if (query.type) return { entries: [{ id: "e9", name: "Old quay", scheduled: false }, { id: "e1", name: "Harbour evening", scheduled: true }] };
      return { entry: { id: query.entry, name: "Old quay" }, schedules: [], needs_you: [], window_days: 180 };
    },
  });
  await els["#tm-p-go"].click();
  assert.deepEqual(pickCalls[0], { type: "page", q: "harbour" });
  assert.equal(els["#tm-p-rows"].children.length, 2);
  const addTimes = els["#tm-p-rows"].children[0].all((n) => n.textContent === "Add times")[0];
  assert.ok(addTimes);
  await addTimes.click();
  assert.equal(els["#tm-s-title"].textContent, "Schedule · Old quay");
  assert.equal(els["#tm-s-start"].value.length, 10, "a new schedule starts today");
  assert.equal(els["#tm-sched"].hidden, false);

  // a one-off time needs an entry, then posts its fields
  const oneoff = [];
  times.init({
    el, say: (m, bad) => said.push([m, bad]), editEntry() {}, openGuests() {}, isOwner: () => true, formatMoney: money, confirmButton: () => el("button"),
    api: async (method, path, body, query) => { if (method === "POST") { oneoff.push([path, body]); return { ok: true }; } return { ...board, from: query.from }; },
  });
  await times.open();
  els["#tm-entry"].value = "";
  await els["#tm-entry"].handlers.change();
  els["#tm-add"].click();
  assert.deepEqual(said.at(-1), ["Pick an entry first.", true]);
  els["#tm-entry"].value = "e1";
  await els["#tm-entry"].handlers.change();
  els["#tm-add"].click();
  assert.equal(els["#tm-oneoff"].hidden, false);
  els["#tm-o-date"].value = "2027-04-10";
  els["#tm-o-time"].value = "18:00";
  els["#tm-o-minutes"].value = "120";
  els["#tm-o-cap"].value = "14";
  await els["#tm-o-save"].click();
  assert.deepEqual(oneoff, [["/admin/times", { entry: "e1", date: "2027-04-10", time: "18:00", duration_minutes: 120, capacity: 14 }]]);
  console.log("times_test: ok");
})();
