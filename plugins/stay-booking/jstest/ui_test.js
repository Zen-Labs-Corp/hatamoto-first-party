// Run with: node jstest/ui_test.js
// Runs ui/app.js against a minimal DOM stub; no dependencies. Lives outside
// ui/ because everything under ui/ is served.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const src = fs.readFileSync(path.join(__dirname, "..", "ui", "app.js"), "utf8");
const deskSrc = fs.readFileSync(path.join(__dirname, "..", "ui", "checkin.js"), "utf8");

class Node {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.handlers = {};
    this.hidden = false;
    this.value = "";
    this.textContent = "";
    this.className = "";
    this.classes = new Set();
    this.attrs = {};
    this.classList = { toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)), add: (c) => this.classes.add(c), remove: (c) => this.classes.delete(c) };
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  select() { this.selected = true; }
  focus() { this.focused = true; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  removeAttribute(k) { delete this.attrs[k]; }
}

// textOf is every text in a subtree, as the page would show it.
function textOf(n) {
  if (typeof n === "string") return n;
  return [n.textContent, ...n.children.map(textOf)].join(" ");
}

function find(n, pred, out = []) {
  if (typeof n === "string") return out;
  if (pred(n)) out.push(n);
  n.children.forEach((c) => find(c, pred, out));
  return out;
}

const reply = (status, obj) => ({ status, body: JSON.stringify(obj) });
const same = (got, want, msg) => assert.equal(JSON.stringify(got), JSON.stringify(want), msg);

const ME = {
  ok: true, role: "owner", currency: "EUR", today: "2027-03-12", timezone: "UTC",
  catalogue: {
    room_types: [{ id: "courtyard", name: "Courtyard", active: true, units: [{ id: 1, label: "104", active: true }, { id: 2, label: "105", active: true }] }],
    rate_plans: [{ id: 1, code: "flex", name: "Flexible", payment_mode: "full", active: true }],
  },
};

// load runs the page; respond(method, path, body) returns {status, body}.
async function load({ role = "owner", respond, timers = [], navigator, execCommand }) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t), body: new Node("body"), execCommand };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body, query) => {
      routes.push({ method, p, body, query });
      if (p === "/admin/me") return reply(200, { ...ME, role });
      return respond(method, p, body, query);
    },
  };
  const mod = { exports: {} };
  let clock = 1000000;
  class FakeDate extends Date { static now() { return clock; } }
  const location = { hash: "" };
  const context = vm.createContext({ document, hatamoto, module: mod, location, setTimeout: (fn) => timers.push(fn), Date: FakeDate, navigator });
  vm.runInContext(deskSrc, context);
  vm.runInContext(src, context);
  await mod.exports.started;
  await new Promise((r) => setTimeout(r, 5));
  return { els, routes, api: mod.exports, tick: (ms) => { clock += ms; } };
}

const TODAY = { ok: true, date: "2027-03-12", arriving: 0, checked_in: 0, leaving: 0, in_house: 0, occupancy_pct: 0, arrivals: [], departures: [], staying: [], clashes: [] };
const quiet = (m, p) => reply(200, p === "/admin/today" ? TODAY : { ok: true, rows: [], extras: [], emails: [], room_types: [] });

(async () => {
  // the sandbox has no modal dialogs, markup injection, network or storage
  for (const bad of [/\b(confirm|alert|prompt)\s*\(/, /innerHTML|insertAdjacentHTML/, /\beval\s*\(/, /hatamoto\.host/, /localStorage/, /\bfetch\s*\(/, /100vh/]) {
    assert.ok(!bad.test(src), `ui/app.js must not match ${bad}`);
  }

  // an editor sees Today, Calendar, Bookings and Check-in only
  let ctx = await load({ role: "editor", respond: quiet });
  for (const t of ["rates", "extras", "channels", "emails"]) assert.equal(ctx.els[`#tab-${t}`].hidden, true, `editor: ${t} hidden`);
  for (const t of ["today", "calendar", "bookings", "checkin"]) assert.equal(ctx.els[`#tab-${t}`].hidden, false, `editor: ${t} shown`);
  // an editor who opens an owner tab by hash lands on Today and never calls its route
  ctx.els["#tab-rates"].hidden = true;
  await ctx.api.showTab("rates");
  assert.equal(ctx.els["#panel-today"].hidden, false);
  assert.ok(!ctx.routes.some((r) => r.p === "/admin/rates"));

  // the owner sees all eight
  ctx = await load({ respond: quiet });
  for (const t of ["today", "calendar", "bookings", "rates", "extras", "channels", "checkin", "emails"]) assert.equal(ctx.els[`#tab-${t}`].hidden, false, `owner: ${t}`);

  // the first load failing with 503 asks for the Database permission
  const notice503 = await (async () => {
    const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
    const mod = { exports: {} };
    const hatamoto = { ready: Promise.resolve(), route: async () => reply(503, { error: "unavailable" }) };
    vm.runInContext(src, vm.createContext({ document: { querySelector: (s) => els[s], createElement: (t) => new Node(t) }, hatamoto, module: mod, location: { hash: "" }, setTimeout }));
    await mod.exports.started;
    return els["#notice"];
  })();
  assert.match(notice503.textContent, /Grant the Database permission/);

  // money follows the currency setting
  ctx = await load({ respond: quiet });
  assert.match(ctx.api.money(600, "EUR"), /6/);
  assert.match(ctx.api.money(600, "EUR"), /€|EUR/);
  assert.equal(ctx.api.parseMoney("12,50", "EUR"), 1250);
  assert.ok(Number.isNaN(ctx.api.parseMoney("12.505", "EUR")));
  assert.equal(ctx.api.plainMoney(1250, "EUR"), "12.50");

  // the calendar: channel bars are purple, a clash shows "!", a held bar is faded, a phone booking says Phone
  const CAL = {
    ok: true, from: "2027-03-12", days: 14, next_unit: 0,
    units: [{ id: 1, label: "104", room_type: "Courtyard", bars: [
      { first: "2027-03-12", end: "2027-03-15", source: "ical", label: "Airbnb", clash: true, held: false },
      { first: "2027-03-16", end: "2027-03-18", source: "direct", label: "<img src=x>", booking_id: 9, clash: false, held: false },
      { first: "2027-03-19", end: "2027-03-20", source: "direct", label: "held", clash: false, held: true },
      { first: "2027-03-21", end: "2027-03-23", source: "block", label: "Painting", block_id: 4, clash: false, held: false },
    ] }],
  };
  ctx = await load({ respond: (m, p) => (p === "/admin/calendar" ? reply(200, CAL) : quiet(m, p)) });
  await ctx.api.showTab("calendar");
  const panel = ctx.els["#panel-calendar"];
  const ical = find(panel, (n) => n.className.includes("bar-ical"));
  assert.equal(ical.length, 1);
  assert.equal(ical[0].colSpan, 3);
  assert.match(textOf(ical[0]), /Airbnb/);
  assert.ok(find(ical[0], (n) => n.className.includes("clash") && n.textContent === "!").length === 1, "clash marker");
  assert.equal(find(panel, (n) => n.className.includes("bar-block")).length, 1);
  assert.ok(find(panel, (n) => n.className.includes("held")).length === 1);
  // guest text stays text: no element is made from it
  assert.ok(textOf(panel).includes("<img src=x>"));
  assert.equal(find(panel, (n) => n.tag === "img").length, 0);
  // empty nights hold one named, clickable button; the cell itself has no handler
  const empties = find(panel, (n) => n.className === "empty");
  assert.ok(empties.length > 0);
  for (const td of empties) {
    assert.equal(td.handlers.click, undefined);
    assert.equal(td.children.length, 1);
    const b = td.children[0];
    assert.equal(b.tag, "button");
    assert.equal(b.className, "night");
    assert.match(b.getAttribute("aria-label"), /^104 Courtyard, /);
    assert.equal(typeof b.handlers.click, "function");
  }
  // booking and block bars are buttons; the channel bar is plain text
  for (const cls of ["bar-direct", "bar-block"]) {
    const bar = find(panel, (n) => n.className.includes(cls) && !n.className.includes("held"))[0];
    const open = find(bar, (n) => n.tag === "button" && n.className === "bar-open");
    assert.equal(open.length, 1, cls);
    assert.equal(typeof open[0].handlers.click, "function");
    assert.ok(open[0].getAttribute("aria-label"));
  }
  assert.equal(find(ical[0], (n) => n.tag === "button").length, 0);
  const region = find(panel, (n) => n.className === "cal-scroll")[0];
  assert.equal(region.tabIndex, 0);
  assert.equal(region.getAttribute("role"), "region");
  assert.equal(region.getAttribute("aria-label"), "Calendar");
  // clicking a night button fills the chooser row
  await empties[0].children[0].handlers.click();
  assert.equal(find(panel, (n) => n.tag === "button" && n.textContent === "+ Phone booking").length, 1);

  // the chooser takes focus; Escape clears it and refocuses the night
  const phoneBtn = find(panel, (n) => n.tag === "button" && n.textContent === "+ Phone booking")[0];
  assert.equal(phoneBtn.focused, true);
  const chooserNode = find(panel, (n) => n.children.includes(phoneBtn))[0];
  const esc = { key: "Escape", preventDefault() {} };
  await chooserNode.handlers.keydown({ key: "Enter", preventDefault() {} });
  assert.equal(chooserNode.children.length, 3, "a non-Escape key does nothing");
  empties[0].children[0].focused = false;
  await chooserNode.handlers.keydown(esc);
  assert.equal(chooserNode.children.length, 0);
  assert.equal(empties[0].children[0].focused, true);

  // the nav has a Block dates button that opens the block form without a preset
  await find(panel, (n) => n.tag === "button" && n.textContent === "Block dates" && n.children.length === 0 && !chooserNode.children.includes(n))[0].handlers.click();
  assert.equal(ctx.els["#panel-block"].hidden, false);
  const scopeSel = find(ctx.els["#panel-block"], (n) => n.tag === "select")[0];
  assert.equal(scopeSel.value, "hotel");

  // Escape on the block and phone forms returns to the calendar; other keys do nothing
  await ctx.els["#panel-block"].handlers.keydown({ key: "Enter", preventDefault() {} });
  assert.equal(ctx.els["#panel-block"].hidden, false);
  await ctx.els["#panel-block"].handlers.keydown(esc);
  assert.equal(ctx.els["#panel-block"].hidden, true);
  assert.equal(ctx.els["#panel-calendar"].hidden, false);
  await empties[0].children[0].handlers.click();
  await find(ctx.els["#panel-calendar"], (n) => n.tag === "button" && n.textContent === "+ Phone booking")[0].handlers.click();
  assert.equal(ctx.els["#panel-phone"].hidden, false);
  await ctx.els["#panel-phone"].handlers.keydown(esc);
  assert.equal(ctx.els["#panel-phone"].hidden, true);
  assert.equal(ctx.els["#panel-calendar"].hidden, false);
  assert.equal(ctx.api.sourceLabel("manual"), "Phone");
  assert.equal(ctx.api.sourceLabel("direct"), "Direct");

  // calendar paging asks for the neighbouring 14 days
  const prev = find(panel, (n) => n.tag === "button" && n.textContent === "< Earlier")[0];
  ctx.routes.length = 0;
  await prev.handlers.click();
  assert.equal(ctx.routes[0].query.from, "2027-02-26");

  // the balance banner opens the bookings tab filtered by balance=due; the filter select sends it too
  ctx = await load({ respond: (m, p) => (p === "/admin/calendar" ? reply(200, { ...CAL, balance_due: { count: 3, cents: 124000, currency: "EUR" } }) : quiet(m, p)) });
  await ctx.api.showTab("calendar");
  const banner = find(ctx.els["#panel-calendar"], (n) => n.tag === "button" && /^Balance due: 3 bookings, /.test(n.textContent));
  assert.equal(banner.length, 1);
  assert.match(banner[0].textContent, /1,240\.00|1\.240,00|1240/);
  ctx.routes.length = 0;
  await banner[0].handlers.click();
  assert.ok(ctx.routes.some((r) => r.p === "/admin/bookings" && r.query.balance === "due"), "the banner opens Bookings with balance=due");
  const dueSel = find(ctx.els["#panel-bookings"], (n) => n.tag === "select" && n.value === "due");
  assert.equal(dueSel.length, 1, "the balance select shows Balance due");
  assert.equal(find(ctx.els["#panel-calendar"], (n) => n.tag === "button" && /^Balance due/.test(n.textContent)).length, 1);
  ctx = await load({ respond: (m, p) => (p === "/admin/calendar" ? reply(200, CAL) : quiet(m, p)) });
  await ctx.api.showTab("calendar");
  assert.equal(find(ctx.els["#panel-calendar"], (n) => n.tag === "button" && /^Balance due/.test(n.textContent)).length, 0, "no banner without a balance");
  ctx = await load({ respond: quiet });
  await ctx.api.showTab("bookings");
  const pick = find(ctx.els["#panel-bookings"], (n) => n.tag === "select").find((n) => n.children.some((o) => o.value === "due"));
  pick.value = "due";
  ctx.routes.length = 0;
  await find(ctx.els["#panel-bookings"], (n) => n.tag === "button" && n.textContent === "Search")[0].handlers.click();
  assert.equal(ctx.routes[0].query.balance, "due");

  // every Bookings filter has a name: a wrapping label or aria-label
  const controls = find(ctx.els["#panel-bookings"], (n) => n.tag === "select" || (n.tag === "input" && n.type === "text"));
  assert.equal(controls.filter((n) => n.tag === "select").length, 3);
  for (const c of controls) assert.ok(c.getAttribute("aria-label"), `unnamed ${c.tag} ${c.value}`);
  same(controls.filter((n) => n.tag === "select").map((n) => n.getAttribute("aria-label")), ["Status", "Source", "Balance"]);

  // booking detail: a guest name with markup renders as text; a phone booking reads Phone; Print opens the card on the Check-in tab
  const DETAIL = { id: 9, code: "CA-4K7Q", guest_name: "<img src=x>", guest_email: "a@example.test", guest_phone: "", arrival_time: "18:00",
    unit: { id: 1, label: "104" }, room_type: "Courtyard", check_in: "2027-03-14", check_out: "2027-03-17", nights: 3, adults: 2, children: 0,
    rate_plan_name: "Flexible", quote: [{ label: "3 nights", cents: 36000 }], total_cents: 36000, paid_cents: 0, balance_cents: 36000, refunded_cents: 0,
    city_tax_cents: 0, currency: "EUR", status: "confirmed", source: "manual", pay_mode: "pay_at_hotel", cancel_deadline: null, notes: [{ body: "quiet room", author_id: "u", created_at: "2027-03-01T10:00:00Z" }], can_refund: true };
  ctx = await load({ respond: (m, p) => (p === "/admin/bookings/9" ? reply(200, { ok: true, booking: DETAIL }) : quiet(m, p)) });
  await ctx.api.openDetail(9);
  const det = ctx.els["#panel-detail"];
  assert.equal(find(det, (n) => n.tag === "img").length, 0);
  assert.ok(textOf(det).includes("Source: Phone"));
  assert.ok(textOf(det).includes("quiet room"));
  const card = find(det, (n) => n.tag === "button" && n.textContent === "Print registration card")[0];
  assert.notEqual(card.disabled, true);
  ctx.routes.length = 0;
  await card.handlers.click();
  await new Promise((r) => setTimeout(r, 5));
  assert.ok(ctx.routes.some((r) => r.method === "GET" && r.p === "/admin/checkin/9"), "the card button opens the card on the Check-in tab");
  assert.equal(ctx.els["#panel-checkin"].hidden, false);
  assert.ok(textOf(det).includes("Check-in Not started") || textOf(det).includes("Check-in  Not started"), "Check-in line");
  assert.ok(textOf(det).includes("2 adults 0 children") && textOf(det).includes("3 nights"));
  // a single child reads singular; the detail highlights Bookings
  const one = await load({ respond: (m, p) => (p === "/admin/bookings/9" ? reply(200, { ok: true, booking: { ...DETAIL, adults: 1, children: 1, checkin: "done" } }) : quiet(m, p)) });
  await one.api.openDetail(9);
  assert.ok(textOf(one.els["#panel-detail"]).includes("1 adult 1 child,"));
  assert.ok(textOf(one.els["#panel-detail"]).includes("Done"));
  assert.ok(!textOf(one.els["#panel-detail"]).includes("Not started"), "a finished check-in is not shown as not started");
  assert.ok(one.els["#tab-bookings"].classes.has("active"), "detail highlights Bookings");
  // Cancel is two clicks and sends refund:false
  const cancel = find(det, (n) => n.tag === "button" && n.textContent === "Cancel booking")[0];
  ctx.routes.length = 0;
  await cancel.handlers.click();
  assert.equal(cancel.textContent, "Confirm cancel");
  assert.equal(ctx.routes.length, 0, "first click: no call");
  ctx.tick(1000);
  await cancel.handlers.click();
  same(ctx.routes[0].body, { refund: false });
  assert.equal(ctx.routes[0].p, "/admin/bookings/9/refund");
  // an editor sees neither Cancel nor Refund
  ctx = await load({ role: "editor", respond: (m, p) => (p === "/admin/bookings/9" ? reply(200, { ok: true, booking: { ...DETAIL, can_refund: false } }) : quiet(m, p)) });
  await ctx.api.openDetail(9);
  assert.equal(find(ctx.els["#panel-detail"], (n) => /Cancel booking|Refund/.test(n.textContent)).length, 0);

  // phone and block forms keep the tab they were opened from highlighted
  ctx = await load({ respond: quiet });
  const openPhone = find(ctx.els["#panel-today"], (n) => n.tag === "button" && n.textContent === "+ Phone booking")[0];
  await openPhone.handlers.click();
  assert.equal(ctx.els["#panel-phone"].hidden, false);
  assert.ok(ctx.els["#tab-today"].classes.has("active"), "Today stays highlighted");
  assert.ok(!ctx.els["#tab-bookings"].classes.has("active"), "Bookings is not highlighted");

  // phone booking: "Book anyway" appears only for an overridable refusal; ticking it asks again with override
  const phoneReplies = (overridable) => (m, p, body) => {
    if (p === "/admin/bookings" && m === "POST" && body.quote_only) {
      if (!body.override) return reply(200, { ok: true, available: false, reason: overridable ? "arrival_day" : "sold_out", message: "This home takes arrivals on Friday.", overridable, available_units: [] });
      return reply(200, { ok: true, available: true, available_units: [{ id: 1, label: "104" }], total_cents: 30000, currency: "EUR", warning: "Booked against a stay rule. This home takes arrivals on Friday." });
    }
    return quiet(m, p);
  };
  const phoneCheckbox = () => find(ctx.els["#panel-phone"], (n) => n.tag === "input" && n.type === "checkbox");
  for (const overridable of [false, true]) {
    ctx = await load({ respond: phoneReplies(overridable) });
    await find(ctx.els["#panel-today"], (n) => n.tag === "button" && n.textContent === "+ Phone booking")[0].handlers.click();
    await find(ctx.els["#panel-phone"], (n) => n.tag === "button" && n.textContent === "Check availability")[0].handlers.click();
    assert.equal(phoneCheckbox().length, overridable ? 1 : 0, `override box for overridable=${overridable}`);
    assert.ok(!ctx.routes.some((r) => r.body && r.body.override), "the first check does not override");
  }
  const box = phoneCheckbox()[0];
  box.checked = true;
  await box.handlers.change();
  await new Promise((r) => setTimeout(r, 5));
  assert.equal(ctx.routes[ctx.routes.length - 1].body.override, true);
  assert.match(textOf(ctx.els["#panel-phone"]), /Booked against a stay rule/);

  // Today: an imported arrival shows the channel and "at OTA", no guest
  const T = { ...TODAY, arriving: 1, arrivals: [{ id: 0, code: "", guest: "", room: "201 Balcony", arrival_time: "", check_in: "2027-03-12", check_out: "2027-03-14", nights: 2, source: "ical", status: "confirmed", currency: "", balance_cents: 0, channel: "Booking.com" }],
    clashes: [{ text: "201 Balcony: Booking.com 14-16 Mar overlaps Ito (direct)" }] };
  ctx = await load({ respond: (m, p) => (p === "/admin/today" ? reply(200, T) : quiet(m, p)) });
  const today = textOf(ctx.els["#panel-today"]);
  assert.ok(today.includes("Booking.com") && today.includes("at OTA"));
  assert.ok(find(ctx.els["#panel-today"], (n) => n.tag === "th" && n.textContent === "Check-in").length === 1, "Check-in column");
  const T2 = { ...T, arrivals: [{ ...T.arrivals[0], id: 5, code: "CA-1", guest: "Ito", channel: "", source: "direct", checkin: "not_started" }] };
  const ctx2 = await load({ respond: (m, p) => (p === "/admin/today" ? reply(200, T2) : quiet(m, p)) });
  assert.ok(textOf(ctx2.els["#panel-today"]).includes("Not started"));
  assert.ok(today.includes("overlaps Ito"));
  assert.equal(find(ctx.els["#panel-today"], (n) => n.textContent === "Mark arrived").length, 0, "no button for a channel row");

  // Online check-in link: Copy and Open on a Today arrival and in the detail. The frame is sandboxed:
  // Open never navigates (no link, no window.open), it shows the link selected in a read-only field.
  const LINK = "https://hotel.example/check-in?t=abc.def";
  const TL = { ...TODAY, arriving: 2, arrivals: [
    { id: 5, code: "CA-1", guest: "Ito", room: "201", arrival_time: "", check_in: "2027-03-12", check_out: "2027-03-14", nights: 2, source: "direct", status: "confirmed", currency: "EUR", balance_cents: 0, channel: "", checkin: "half_done", checkin_url: LINK },
    { id: 6, code: "CA-2", guest: "Mara", room: "202", arrival_time: "", check_in: "2027-03-12", check_out: "2027-03-14", nights: 2, source: "direct", status: "confirmed", currency: "EUR", balance_cents: 0, channel: "", checkin: "done" }] };
  const todayWithLinks = (extra = {}) => load({ ...extra, respond: (m, p) => (p === "/admin/today" ? reply(200, TL) : quiet(m, p)) });
  const linkParts = (root) => ({
    line: find(root, (n) => n.className === "checkin-link")[0],
    copy: find(root, (n) => n.tag === "button" && n.textContent === "Copy check-in link")[0],
    open: find(root, (n) => n.tag === "button" && n.textContent === "Open")[0],
    box: find(root, (n) => n.className === "linkbox")[0],
    hint: (find(root, (n) => n.className === "checkin-link")[0] || { children: [] }).children[4],
  });

  // today arrival with checkin_url shows Copy and Open
  ctx = await todayWithLinks();
  let lp = linkParts(ctx.els["#panel-today"]);
  assert.ok(lp.line && lp.copy && lp.open, "Copy and Open on the arrival with a link");
  assert.equal(find(ctx.els["#panel-today"], (n) => n.className === "checkin-link").length, 1, "only the arrival with a link");
  assert.ok(textOf(lp.line).includes("Online check-in: Half done"));
  assert.equal(lp.box.hidden, true);
  assert.equal(lp.box.value, LINK);

  // today arrival without checkin_url shows the state only
  const plainRow = find(ctx.els["#panel-today"], (n) => n.tag === "tr").find((r) => textOf(r).includes("Mara"));
  assert.ok(textOf(plainRow).includes("Done") && !textOf(plainRow).includes("Copy check-in link"));

  // detail shows Online check-in link actions
  ctx = await load({ respond: (m, p) => (p === "/admin/bookings/9" ? reply(200, { ok: true, booking: { ...DETAIL, checkin_url: LINK, checkin: "done" } }) : quiet(m, p)) });
  await ctx.api.openDetail(9);
  lp = linkParts(ctx.els["#panel-detail"]);
  assert.ok(lp.copy && lp.open && textOf(lp.line).includes("Online check-in: Done"));
  ctx = await load({ respond: (m, p) => (p === "/admin/bookings/9" ? reply(200, { ok: true, booking: DETAIL }) : quiet(m, p)) });
  await ctx.api.openDetail(9);
  assert.equal(linkParts(ctx.els["#panel-detail"]).copy, undefined, "no link, no actions");

  // copy uses the clipboard when it works
  let written = [];
  ctx = await todayWithLinks({ navigator: { clipboard: { writeText: async (t) => { written.push(t); } } }, execCommand: () => assert.fail("no fallback needed") });
  lp = linkParts(ctx.els["#panel-today"]);
  await lp.copy.handlers.click();
  same(written, [LINK]);
  assert.equal(ctx.els["#notice"].textContent, "Check-in link copied.");
  assert.equal(lp.box.hidden, true);

  // copy falls back to execCommand when clipboard rejects
  ctx = await todayWithLinks({ navigator: { clipboard: { writeText: async () => { throw new Error("denied"); } } }, execCommand: (c) => c === "copy" });
  lp = linkParts(ctx.els["#panel-today"]);
  await lp.copy.handlers.click();
  assert.equal(lp.box.hidden, false);
  assert.equal(lp.box.selected, true, "the field is selected before execCommand");
  assert.equal(ctx.els["#notice"].textContent, "Check-in link copied.");

  // copy asks for Ctrl+C when both fail (and when there is no clipboard API at all)
  for (const navigator of [{ clipboard: { writeText: async () => { throw new Error("denied"); } } }, {}, undefined]) {
    ctx = await todayWithLinks({ navigator, execCommand: () => false });
    lp = linkParts(ctx.els["#panel-today"]);
    await lp.copy.handlers.click();
    assert.equal(lp.box.hidden, false);
    assert.equal(lp.box.selected, true);
    assert.match(lp.hint.textContent, /Ctrl\+C/);
    assert.equal(lp.hint.hidden, false);
  }

  // open reveals the selected link and never navigates
  ctx = await todayWithLinks({ navigator: undefined });
  lp = linkParts(ctx.els["#panel-today"]);
  await lp.open.handlers.click();
  assert.equal(lp.box.hidden, false);
  assert.equal(lp.box.selected, true);
  assert.equal(lp.box.readOnly, true);
  assert.equal(lp.hint.textContent, "The admin page cannot open a new tab: paste this link into a new browser tab.");
  assert.equal(find(ctx.els["#panel-today"], (n) => n.tag === "a").length, 0, "no anchor for the link");
  assert.ok(!/window\.open|location\s*=|location\.(href|assign|replace)|target\s*[:=]/.test(src), "ui/app.js never opens or navigates");

  // Channels: the feed address field is empty after Save and only host…tail is shown
  const CH = { ok: true, site_origin: "https://hotel.example.test", room_types: [{ id: "courtyard", name: "Courtyard", active: true, units: 2,
    feeds: [{ id: 3, channel: "booking", host: "admin.booking.com", tail: "ab12", last_ok_at: null, last_error: "blocked host", last_count: 0, fail_count: 1 },
      { id: 4, channel: "outlook", host: "outlook.office365.com", tail: "ics", last_ok_at: null, last_error: "blocked host", last_count: 0, fail_count: 3 }],
    export: { created_at: null, path: "/p/stay-booking/ical/courtyard" } }] };
  let saved = false;
  ctx = await load({ respond: (m, p, body) => {
    if (p === "/admin/channels" && m === "GET") return reply(200, CH);
    if (p === "/admin/channels" && body.action === "save_feed") { saved = true; return reply(200, { ok: true }); }
    if (p === "/admin/channels" && body.action === "new_export_link") return reply(200, { ok: true, url: "https://hotel.example.test/p/stay-booking/ical/courtyard?token=abc", path: "/p/stay-booking/ical/courtyard" });
    return quiet(m, p);
  } });
  await ctx.api.showTab("channels");
  let chan = ctx.els["#panel-channels"];
  assert.ok(textOf(chan).includes("admin.booking.com…ab12"));
  assert.ok(textOf(chan).includes("failed") && textOf(chan).includes("we keep the last good data"));
  assert.ok(textOf(chan).includes("failing") && textOf(chan).includes("Not synced yet".toLowerCase()), "three failed reads read failing");
  assert.equal(textOf(chan).split("failing").length, 2, "one failed read is not yet failing");
  // Booking.com already has a feed here: the select starts on the next free channel
  assert.equal(find(chan, (n) => n.tag === "select")[0].value, "airbnb");
  const channelLabels = find(chan, (n) => n.tag === "select")[0].children.map((o) => o.textContent);
  assert.ok(channelLabels.includes("Outlook") && channelLabels.includes("iCloud"), "Outlook and iCloud can be filed");
  const urlInput = find(chan, (n) => n.type === "url")[0];
  urlInput.value = "https://admin.booking.com/hotel/ical.html?t=secret";
  const saveBtn = find(chan, (n) => n.tag === "button" && n.textContent === "Save")[0];
  await saveBtn.handlers.click();
  assert.ok(saved);
  assert.equal(urlInput.value, "", "address cleared after save");
  await new Promise((r) => setTimeout(r, 5));
  chan = ctx.els["#panel-channels"];
  assert.ok(!textOf(chan).includes("secret"), "the address is never shown again");
  // no copyable export field before New link: an address without its token never works
  assert.equal(find(chan, (n) => n.className === "copy").length, 0, "no tokenless export address");
  assert.ok(textOf(chan).includes("Link hidden. Press New link to get a new address (the old one stops working)."));
  // New link is two clicks and shows the new URL once; reopening the tab drops it
  const newLink = find(chan, (n) => n.tag === "button" && n.textContent === "New link")[0];
  await newLink.handlers.click();
  assert.equal(newLink.textContent, "Confirm new link");
  ctx.tick(1000);
  await newLink.handlers.click();
  assert.ok(find(chan, (n) => n.className === "copy").some((n) => n.value.includes("token=abc")));
  assert.ok(textOf(chan).includes("Copy it now; we only keep a fingerprint"));
  await ctx.api.openChannels();
  assert.ok(find(ctx.els["#panel-channels"], (n) => n.className === "copy").every((n) => !n.value.includes("token=")));

  // Emails: Reset to default is two clicks
  const EM = { ok: true, emails: [{ kind: "confirmation", subject: "Your booking {code}", body: "Hello {guest}", custom: false, placeholders: ["{guest}", "{code}"] }] };
  ctx = await load({ respond: (m, p) => (p === "/admin/emails" && m === "GET" ? reply(200, EM) : p === "/admin/emails" ? reply(200, { ok: true }) : quiet(m, p)) });
  await ctx.api.showTab("emails");
  const kindLabels = find(ctx.els["#panel-emails"], (n) => n.tag === "button").map((n) => n.textContent);
  for (const l of ["House guide", "Balance due", "Balance reminder", "Balance paid", "Balance unpaid (to you)"]) assert.ok(kindLabels.includes(l), `emails tab: ${l}`);
  const reset = find(ctx.els["#panel-emails"], (n) => n.tag === "button" && n.textContent === "Reset to default")[0];
  ctx.routes.length = 0;
  await reset.handlers.click();
  assert.equal(reset.textContent, "Confirm reset");
  assert.equal(ctx.routes.length, 0);
  ctx.tick(1000);
  await reset.handlers.click();
  same(ctx.routes[0].body, { kind: "confirmation", op: "reset" });

  // Restrictions: weekday masks round-trip (Mon=1 ... Sun=64); all or none boxes is null (every day)
  const RATES = {
    ok: true, child_free_under_age: 3, room_types: [{ id: "casa", name: "Casa", active: true, stay_kind: "entire_place", turnover_nights: 1 }], units: [],
    rate_plans: [{ id: 2, code: "long", name: "Long", payment_mode: "full", deposit_percent: 0, child_supplement_cents: 0, extra_adult_cents: 0, cancellation_key: "", active: true, cancel_days_before: null, weekly_discount_percent: 10, monthly_discount_percent: 20 }], seasons: [], prices: [], fees: [],
    restrictions: [{ id: 5, rate_plan_id: null, room_type_id: "casa", first_night: "2027-07-01", last_night: "2027-08-31", min_stay: 60, closed_arrival: false, closed_departure: false, arrival_days: 17, departure_days: null }],
  };
  ctx = await load({ respond: (m, p) => (p === "/admin/rates" && m === "GET" ? reply(200, RATES) : p === "/admin/rates" ? reply(200, { ok: true, id: 5 }) : quiet(m, p)) });
  await ctx.api.showTab("rates");
  const dayBoxes = find(ctx.els["#panel-rates"], (n) => n.className === "days");
  let sent;
  const arrive = dayBoxes[0].children.map((l) => l.children[0].checked);
  same(arrive, [true, false, false, false, true, false, false], "Mon and Fri are checked");
  assert.ok(dayBoxes[1].children.every((l) => !l.children[0].checked), "no departure restriction shows no box checked");
  const saveButtons = () => find(ctx.els["#panel-rates"], (n) => n.tag === "button" && n.textContent === "Save");
  const saveRow = () => saveButtons()[2]; // room type, rate plan, restriction

  // Room types are a fixed table: kind shown, turnover edited, no Add, no Delete; only id and turnover are sent
  assert.match(textOf(ctx.els["#panel-rates"]), /Whole home/);
  ctx.routes.length = 0;
  await saveButtons()[0].handlers.click();
  same(ctx.routes.find((r) => r.method === "POST").body, { kind: "room_type", op: "save", row: { id: "casa", turnover_nights: 1 } });
  ctx.routes.length = 0;
  await saveButtons()[1].handlers.click();
  sent = ctx.routes.find((r) => r.method === "POST").body.row;
  assert.equal(sent.weekly_discount_percent, 10);
  assert.equal(sent.monthly_discount_percent, 20);
  const roomTable = find(ctx.els["#panel-rates"], (n) => n.tag === "table")[0];
  assert.equal(find(roomTable, (n) => n.tag === "button" && /^(Add|Delete)$/.test(n.textContent)).length, 0, "no Add or Delete on room types");
  ctx.routes.length = 0;
  await saveRow().handlers.click();
  sent = ctx.routes.find((r) => r.method === "POST").body.row;
  assert.equal(sent.arrival_days, 17);
  assert.equal(sent.departure_days, null);
  assert.equal(sent.min_stay, 60);
  const again = find(ctx.els["#panel-rates"], (n) => n.className === "days"); // the save reloaded the tab
  again[0].children.forEach((l) => { l.children[0].checked = true; });
  again[1].children[2].children[0].checked = true; // Wednesday only
  ctx.routes.length = 0;
  await saveRow().handlers.click();
  sent = ctx.routes.find((r) => r.method === "POST").body.row;
  assert.equal(sent.arrival_days, null, "all seven days is every day");
  assert.equal(sent.departure_days, 4);

  // Extras: unit labels
  assert.equal(ctx.api.EXTRA_UNITS.guest_night, "per guest per night");
  assert.equal(ctx.api.EXTRA_UNITS.stay, "per stay");
  const EX = { ok: true, extras: [{ id: 1, code: "breakfast", name: "Breakfast", unit: "guest_night", price_cents: 1200, cap_per_night: null, active: true, sort: 0 }] };
  ctx = await load({ respond: (m, p) => (p === "/admin/extras" ? reply(200, EX) : quiet(m, p)) });
  await ctx.api.showTab("extras");
  const sel = find(ctx.els["#panel-extras"], (n) => n.tag === "select")[0];
  assert.equal(sel.children.find((o) => o.value === "guest_night").textContent, "per guest per night");
  // saving sends exactly the row's fields (the route refuses unknown keys)
  ctx.routes.length = 0;
  await find(ctx.els["#panel-extras"], (n) => n.tag === "button" && n.textContent === "Save")[0].handlers.click();
  same(ctx.routes[0].body, { op: "save", row: { id: 1, code: "breakfast", name: "Breakfast", unit: "guest_night", price_cents: 1200, cap_per_night: null, active: true, sort: 0 } });

  // Stay info: the tab shows for an owner with a whole home only
  const HOME = { id: "larch", name: "Larch Cabin", active: true, kind: "entire_place", units: [{ id: 3, label: "larch", active: true }] };
  const SI = { ok: true, stay_info: { room_type_id: "larch", name: "Larch Cabin", address: "1 Larch Lane", arrival_window: "16:00-20:00", directions: "Turn left",
    wifi_name: "Larch", access_code_hint: "•••• 19", wifi_password_hint: "", has_access_code: true, has_wifi_password: false,
    check_in_from: "16:00", check_out_by: "10:00", guide_days_before: 7, updated_at: null } };
  const loadHome = async (role) => {
    const saved = ME.catalogue.room_types;
    ME.catalogue.room_types = [...saved, HOME];
    try {
      return await load({ role, respond: (m, p) => (p === "/admin/stayinfo/larch" ? reply(200, SI) : quiet(m, p)) });
    } finally { ME.catalogue.room_types = saved; }
  };
  ctx = await load({ respond: quiet });
  assert.equal(ctx.els["#tab-stayinfo"].hidden, true, "no whole home: tab hidden");
  assert.equal(ctx.api.homesOf(ME).length, 0);
  ctx = await loadHome("editor");
  assert.equal(ctx.els["#tab-stayinfo"].hidden, true, "editor: tab hidden");
  ctx = await loadHome("owner");
  assert.equal(ctx.els["#tab-stayinfo"].hidden, false, "owner with a home: tab shown");
  assert.equal(ctx.api.homesOf(ctx.api.state.me).length, 1);
  await ctx.api.showTab("stayinfo");
  const siPanel = ctx.els["#panel-stayinfo"];
  const shown = textOf(siPanel);
  assert.ok(shown.includes("Shown to guests 7 days before arrival"), shown);
  assert.ok(shown.includes("Check-in from 16:00"), shown);
  assert.ok(find(siPanel, (n) => n.tag === "h2")[0].textContent.includes("Stay info \u203a"), "heading names the home");
  const stackLabels = find(siPanel, (n) => n.tag === "label" && n.className === "stack");
  assert.ok(stackLabels.length >= 6, "each field is a stacked label");
  for (const l of stackLabels) assert.equal(l.children[0].className, "label-text", "text above its control");
  assert.ok(find(siPanel, (n) => n.tag === "label" && n.className === "stack check").length >= 1, "Remove on its own line");
  const inputs = find(siPanel, (n) => n.tag === "input" && n.type === "password");
  assert.equal(inputs.length, 2);
  assert.equal(inputs[0].placeholder, "•••• 19 (sealed, write-only)");
  assert.equal(inputs[1].placeholder, "Leave empty to keep");
  for (const i of inputs) { assert.equal(i.value, ""); assert.equal(i.autocomplete, "new-password"); }
  assert.ok(!JSON.stringify(siPanel, (k, v) => (k === "handlers" || k === "classList" ? undefined : v)).includes("4819"));
  // saving posts the secret only when typed, then clears the field
  const siSave = () => find(ctx.els["#panel-stayinfo"], (n) => n.tag === "button" && n.textContent === "Save")[0];
  ctx.routes.length = 0;
  await siSave().handlers.click();
  same(ctx.routes[0].body, { address: "1 Larch Lane", arrival_window: "16:00-20:00", directions: "Turn left", wifi_name: "Larch" });
  assert.equal(ctx.routes[0].method, "POST");
  assert.equal(ctx.routes[0].p, "/admin/stayinfo/larch");
  const pw = find(ctx.els["#panel-stayinfo"], (n) => n.tag === "input" && n.type === "password");
  pw[0].value = "4819";
  ctx.routes.length = 0;
  await siSave().handlers.click();
  assert.equal(ctx.routes[0].body.access_code, "4819");
  assert.ok(!("wifi_password" in ctx.routes[0].body));
  assert.equal(pw[0].value, "", "the typed secret is cleared");
  // the remove clearBox sends the clear flag
  const clearBox = find(ctx.els["#panel-stayinfo"], (n) => n.tag === "input" && n.type === "checkbox")[0];
  clearBox.checked = true;
  clearBox.handlers.change();
  ctx.routes.length = 0;
  await siSave().handlers.click();
  assert.equal(ctx.routes[0].body.clear_access_code, true);

  console.log("ui_test.js: ok");
})().catch((e) => { console.error(e); process.exit(1); });
