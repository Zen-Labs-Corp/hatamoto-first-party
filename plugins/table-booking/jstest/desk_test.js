// Run with: node jstest/desk_test.js
// Runs ui/app.js and then ui/desk.js in one context against a minimal DOM
// stub, as the browser loads them; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const ui = (name) => fs.readFileSync(path.join(__dirname, "..", "ui", name), "utf8");
const appSrc = ui("app.js");
const giftSrc = ui("giftcards.js");
const deskSrc = ui("desk.js");
const html = ui("index.html");
const css = ui("app.css");

class Node {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.handlers = {};
    this.hidden = false;
    this.value = "";
    this.checked = false;
    this.textContent = "";
    this.className = "";
    this.classes = new Set();
    this.classList = { toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)), add: (c) => this.classes.add(c), remove: (c) => this.classes.delete(c) };
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
}

const textOf = (n) => (typeof n === "string" ? n : [n.textContent, ...n.children.map(textOf)].join(" "));
function find(n, pred, out = []) {
  if (typeof n === "string") return out;
  if (pred(n)) out.push(n);
  n.children.forEach((c) => find(c, pred, out));
  return out;
}
const same = (got, want, msg) => assert.equal(JSON.stringify(got), JSON.stringify(want), msg);
const reply = (status, obj) => ({ status, body: JSON.stringify(obj) });

const slot = (id, from, to, name, party, extra = {}) => ({ id, from, to, name, party, status: "confirmed", flags: [], ...extra });
const booking = (id, time, extra = {}) => ({
  id, ref: `TB-${id}`, time, name: "Costa", phone: "", occasion: "", staff_note: "", diet: "", diet_error: false, party: 2, tables: ["T1"],
  status: "confirmed", source: "online", visits: 0, no_shows: 0, card_saved: false, chargeable: false, fee_cents: 0, ...extra,
});
const DAY = {
  ok: true, date: "2027-01-15", currency: "EUR", currency_exp: 2, truncated: false,
  tables: [
    { id: 11, label: "T1", seats: 4, area: "Inside", held: false },
    { id: 12, label: "T2", seats: 4, area: "Inside", held: false },
    { id: 13, label: "G1", seats: 6, area: "Garden", held: true },
  ],
  blocks: [],
  held: [{ enquiry_id: 5, area_id: 9, area: "Garden", space_name: "Garden room", party: 30, at_time: "19:00" }],
  services: [{
    id: 1, name: "Dinner", first: "19:00", last: "20:00", closed: false, closed_reason: "", covers: 71, bookings: 18, walkin_seats: 6, notes: 3, spaces_held: 1, pace: 16,
    cells: [{ time: "19:00", arrivals: 18, covers: 18 }, { time: "19:15", arrivals: 4, covers: 22 }],
    rows: [
      { label: "T1", seats: 4, held: false, free: false, bookings: [slot(1, "19:00", "20:30", "Costa", 2)], blocks: [] },
      { label: "T1+T2", seats: 8, held: false, free: false, bookings: [slot(2, "19:15", "20:15", "Pereira", 6, { flags: ["occasion"] })], blocks: [{ id: 3, from: "20:30", to: "21:00", reason: "Repair" }] },
      { label: "G1", seats: 6, held: true, free: false, bookings: [], blocks: [] },
    ],
    list: [
      booking(1, "19:00"),
      booking(2, "19:15", { name: "Pereira", party: 6, tables: ["T1", "T2"], occasion: "birthday", diet: "coeliac", visits: 2, status: "confirmed", card_saved: true }),
      booking(3, "19:30", { name: "Mendes", status: "no_show", chargeable: true, fee_cents: 4000 }),
      booking(4, "19:45", { name: "Ribeiro", status: "seated" }),
    ],
  }],
};
const GUEST = { ok: true, guest: { id: 9, name: "Ana", email: "ana@example.com", phone: "", news_opt_in: true, news_consent_at: "2026-12-01", news_consent_text: "Send me news", visits: 3, no_shows: 1, note: "likes the corner" },
  bookings: [{ ref: "TB-1", date: "2027-01-01", time: "19:00", party: 2, status: "left", source: "phone" }] };

async function load({ role = "owner", handler = () => null, download = undefined } = {}) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const printed = [];
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body, query) => {
      if (p.includes("?")) return { status: 0, error: "bad route" };
      routes.push({ method, p, body, query });
      const custom = handler(method, p, body, query);
      if (custom) return custom;
      if (p === "/admin/status") return reply(200, { ok: true, role, counts: {}, currency: "EUR", currency_exp: 2, payments: {} });
      if (p === "/admin/desk") return reply(200, DAY);
      if (p === "/admin/guests") return reply(200, { ok: true, guests: [{ id: 9, name: "Ana", email: "ana@example.com", visits: 3, no_shows: 1, last_visit: "2027-01-01" }] });
      if (p === "/admin/guests/9") return reply(200, GUEST);
      if (p === "/admin/exports/bookings.csv") return { status: 200, body: "reference,date\n" };
      if (/^\/admin\/setup\//.test(p) && method === "GET") return reply(200, { ok: true, rows: [] });
      return reply(200, { ok: true, status: "seated", ref: "TB-9" });
    },
  };
  if (download) hatamoto.download = download;
  const mod = { exports: {} };
  let clock = Date.UTC(2027, 0, 15, 12);
  class FakeDate extends Date { static now() { return clock; } }
  const context = vm.createContext({
    document, hatamoto, module: mod, setTimeout: () => 0, Date: FakeDate,
    window: { print: () => printed.push(1) },
  });
  vm.runInContext(appSrc, context);
  const app = mod.exports;
  // the browser loads every tab file before the page boots
  context.module = { exports: {} };
  vm.runInContext(giftSrc, context);
  const dmod = { exports: {} };
  context.module = dmod;
  vm.runInContext(deskSrc, context);
  await app.started;
  return { els, routes, app, printed, d: dmod.exports, tick: (ms) => { clock += ms; }, today: els["#panel-today"], guests: els["#panel-guests"], notice: els["#notice"] };
}

const posts = (ctx) => ctx.routes.filter((r) => r.method === "POST");
const button = (n, text) => find(n, (x) => x.tag === "button" && x.textContent === text)[0];
const input = (n, name) => find(n, (x) => x.name === name)[0];

(async () => {
  for (const bad of [/innerHTML|insertAdjacentHTML/, /\beval\s*\(/, /\b(confirm|alert|prompt)\s*\(/, /\bfetch\s*\(/, /localStorage/, /https?:\/\//i, /\sstyle\s*=|\.style\b|cssText/]) {
    assert.ok(!bad.test(deskSrc), `ui/desk.js must not match ${bad}`);
  }
  assert.ok(html.indexOf('src="giftcards.js"') < html.indexOf('src="desk.js"'), "desk.js loads after giftcards.js");
  assert.ok(html.indexOf('src="app.js"') < html.indexOf('src="desk.js"'));
  assert.ok(/@media print[^]*@page \{ size: A4; margin: 12mm/.test(css) && /\.tb-sitting \{ break-after: page/.test(css), "print rules");
  assert.ok(/\.tb-timeline \{ overflow-x: auto; max-width: 100%/.test(css), "the timeline scrolls in its own box");

  // the tab loads the day and shows the KPI strip of the mockup
  let ctx = await load();
  await ctx.app.showTab("today");
  same(ctx.routes.at(-1), { method: "GET", p: "/admin/desk", body: null, query: undefined });
  assert.equal(ctx.today.hidden, false);
  assert.equal(ctx.els["#panel-setup"].hidden, true);
  assert.ok(ctx.els["#tab-today"].handlers.click && ctx.els["#tab-guests"].handlers.click, "the tabs are wired");
  assert.equal(ctx.d.deskKpiText(DAY.services[0]), "71 covers booked | 18 bookings | 6 walk-in seats held | 3 notes to read | 1 space held");
  assert.ok(textOf(ctx.today).includes("71 covers booked | 18 bookings"));
  assert.ok(textOf(ctx.today).includes("Covers per 15 minutes (pacing limit 16)"));
  const cells = find(ctx.today, (n) => /\btb-cell\b/.test(n.className));
  same(cells.map((c) => /\bover\b/.test(c.className)), [true, false], "arrivals over the pace are marked");

  // the timeline: own scroll box, combination label, block bar, one held bar
  const tl = find(ctx.today, (n) => /\btb-timeline\b/.test(n.className))[0];
  assert.equal(tl.role, "region");
  assert.equal(tl.tabIndex, 0);
  const t = ctx.d.deskTimelineRows(DAY.services[0], DAY);
  same(t.rows.map((r) => r.label), ["T1", "T1+T2", "G1"]);
  assert.equal(t.times[0], "19:00");
  const sum = (r) => r.segments.reduce((n, s) => n + s.span, 0);
  assert.ok(t.rows.every((r) => sum(r) === t.times.length), "every row spans the same columns");
  same(t.rows[2].segments, [{ kind: "held", span: t.times.length, text: "Held: Garden room" }]);
  assert.ok(t.rows[1].segments.some((s) => s.kind === "block" && s.text === "Blocked: Repair"));
  assert.ok(t.rows[1].segments.some((s) => s.kind === "booking" && s.text.includes("Pereira 6") && s.text.includes("\u2605")));
  assert.ok(textOf(tl).includes("T1+T2 \u00b7 8"));

  // list: visit count, notes, status, card saved
  const row = (id) => textOf(find(ctx.today, (n) => n.id === `desk-row-${id}`)[0]);
  assert.ok(row(2).includes("3rd visit") && row(2).includes("\u2605 birthday") && row(2).includes("\u26a0 coeliac") && row(2).includes("Booked \u00b7 card saved"));
  assert.ok(row(3).includes("No-show") && row(4).includes("Seated"));

  // actions: seated, left, no-show (armed), charge only when chargeable
  const rowNode = (id) => find(ctx.today, (n) => n.id === `desk-row-${id}`)[0];
  assert.ok(button(rowNode(1), "Seated") && button(rowNode(1), "No-show"));
  assert.ok(!button(rowNode(1), "Charge \u20ac40?") && !button(rowNode(2), "Charge \u20ac40?"), "charge only when chargeable");
  assert.ok(button(rowNode(3), "Charge \u20ac40?"));
  assert.ok(button(rowNode(4), "Left") && !button(rowNode(4), "Seated"));
  await button(rowNode(1), "Seated").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/bookings/1/seated", body: null, query: undefined });
  assert.equal(ctx.routes.at(-1).p, "/admin/desk", "the day is reloaded");
  await button(rowNode(4), "Left").handlers.click();
  assert.equal(posts(ctx).at(-1).p, "/admin/bookings/4/left");
  let arm = button(rowNode(1), "No-show");
  await arm.handlers.click();
  const n = posts(ctx).length;
  assert.equal(arm.textContent, "Confirm no-show");
  ctx.tick(1000);
  await arm.handlers.click();
  assert.equal(posts(ctx).length, n + 1);
  same(posts(ctx).at(-1).body, { charge: false });
  arm = button(rowNode(3), "Charge \u20ac40?");
  await arm.handlers.click();
  ctx.tick(1000);
  await arm.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/bookings/3/no-show", body: { charge: true }, query: undefined });

  // notes: the staff note is posted, the diet note only when it changed
  await button(rowNode(2), "Note").handlers.click();
  const nf = ctx.els["#desk-slot-2"].children[0];
  input(nf, "staff_note").value = "window seat";
  await button(nf, "Save").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/bookings/2/note", body: { staff_note: "window seat" }, query: undefined });

  // held areas: banner for every area, tables of a held area are not pickable
  assert.equal(ctx.d.deskPickableTables(DAY).map((x) => x.label).join(), "T1,T2");
  assert.ok(!find(ctx.today, (n) => n.id === "desk-banner").length);
  await button(ctx.today, "+ Phone booking").handlers.click();
  const form = find(ctx.today, (n) => n.id === "desk-form")[0];
  const labels = find(input(form, "table"), (x) => x.tag === "option").map((o) => o.textContent);
  same(labels, ["Any table", "T1 \u00b7 4", "T2 \u00b7 4"], "G1 is not offered");

  // a phone booking posts the entry; a refusal for a held area shows the fixed text
  input(form, "name").value = "Ana";
  input(form, "party").value = "4";
  input(form, "time").value = "19:30";
  await button(form, "Add booking").handlers.click();
  const entry = posts(ctx).at(-1);
  assert.equal(entry.p, "/admin/desk/bookings");
  assert.equal(entry.body.kind, "phone");
  assert.equal(entry.body.party, 4);
  assert.equal(entry.body.name, "Ana");
  assert.equal(entry.body.service_id, 1);
  assert.equal(ctx.notice.textContent, "Booking added TB-9.");
  ctx = await load({ handler: (m, p) => (p === "/admin/desk/bookings" ? reply(409, { ok: false, error: "area_held" }) : null) });
  await ctx.app.showTab("today");
  await button(ctx.today, "+ Walk-in").handlers.click();
  const walk = find(ctx.today, (n) => n.id === "desk-form")[0];
  assert.equal(input(walk, "party").value, "2", "walk-in defaults to a party of 2");
  assert.equal(input(walk, "date").disabled, true, "a walk-in is for today");
  await button(walk, "Add booking").handlers.click();
  assert.equal(ctx.notice.textContent, "This area is held for a private booking. Release it in Private dining first.");
  assert.ok(ctx.notice.classes.has("error"));
  assert.equal(posts(ctx).at(-1).body.kind, "walk_in");
  assert.equal(posts(ctx).at(-1).body.date, "");

  // an all-areas hold shows a banner
  const all = { ...DAY, held: [{ ...DAY.held[0], area_id: 0 }] };
  ctx = await load({ handler: (m, p) => (p === "/admin/desk" ? reply(200, all) : null) });
  await ctx.app.showTab("today");
  assert.ok(textOf(find(ctx.today, (n) => n.id === "desk-banner")[0]).includes("Every area is held for a private booking (Garden room)"));

  // close a service and block tables
  ctx = await load();
  await ctx.app.showTab("today");
  await button(ctx.today, "Close a service").handlers.click();
  let f = find(ctx.today, (n) => n.id === "desk-form")[0];
  input(f, "service_id").value = "1";
  input(f, "reason").value = "Wind";
  await button(f, "Close").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/setup/closures", body: { id: 0, first_day: "2027-01-15", last_day: "2027-01-15", service_id: 1, reason: "Wind" }, query: undefined });
  await button(ctx.today, "Block tables").handlers.click();
  f = find(ctx.today, (n) => n.id === "desk-form")[0];
  input(f, "table-11").checked = true;
  input(f, "reason").value = "Repair";
  await button(f, "Block").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/blocks", body: { table_ids: [11], date: "2027-01-15", from: "18:00", to: "22:00", reason: "Repair" }, query: undefined });

  // print view: the body class, the hint, one section per sitting, the timeline stays out
  await button(ctx.today, "Print the list").handlers.click();
  assert.ok(ctx.els.body.classes.has("tb-print-view"));
  assert.ok(textOf(ctx.today).includes("Press Ctrl+P (Cmd+P on a Mac) to print. One page per sitting."));
  assert.equal(ctx.printed.length, 1);
  assert.equal(find(ctx.today, (n) => n.tag === "section" && n.className === "tb-sitting").length, 1);
  assert.ok(/body\.tb-print-view[^{]*\.tb-timeline[^{]*\{ display: none/.test(css), "the print view hides the timeline");
  await button(ctx.today, "Back to Today").handlers.click();
  assert.ok(!ctx.els.body.classes.has("tb-print-view"));

  // the Gift card button only opens the Gift cards tab
  const before = ctx.routes.length;
  await button(ctx.today, "Gift card").handlers.click();
  assert.equal(ctx.els["#panel-giftcards"].hidden, false);
  assert.ok(ctx.routes.slice(before).every((r) => !r.p.includes("redeem")), "no redeem logic here");

  // guests: search, detail with opt-in and note, history
  ctx = await load();
  await ctx.app.showTab("guests");
  same(ctx.routes.at(-1), { method: "GET", p: "/admin/guests", body: null, query: undefined });
  input(ctx.guests, "q").value = "ana";
  await button(ctx.guests, "Find").handlers.click();
  same(ctx.routes.at(-1).query, { q: "ana" });
  await button(find(ctx.guests, (n) => n.id === "desk-guest-9")[0], "Ana").handlers.click();
  const dt = textOf(find(ctx.guests, (n) => n.id === "desk-guest-detail")[0]);
  assert.ok(dt.includes("Visits: 3") && dt.includes("No-shows: 1") && dt.includes("Yes, 2026-12-01: Send me news") && dt.includes("TB-1"));
  const noteBox = input(ctx.guests, "note");
  assert.equal(noteBox.value, "likes the corner");
  noteBox.value = "no nuts";
  await button(ctx.guests, "Save").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/guests/9/note", body: { note: "no nuts" }, query: undefined });
  await button(ctx.guests, "Back").handlers.click();
  input(ctx.guests, "q").value = "a";
  await button(ctx.guests, "Find").handlers.click();
  assert.ok(ctx.notice.classes.has("error"), "a one-letter search is refused before any call");

  // CSV: owner only, query not in the path, download when the page offers it
  same(ctx.d.deskCsvPath("2027-01-01", "2027-01-31"), { path: "/admin/exports/bookings.csv", query: { from: "2027-01-01", to: "2027-01-31" } });
  assert.equal(ctx.d.deskCsvPath("2027-01-01&x=1", "2027-01-31"), null);
  assert.ok(button(ctx.guests, "Export CSV"));
  await button(ctx.guests, "Export CSV").handlers.click();
  assert.equal(ctx.routes.at(-1).p, "/admin/exports/bookings.csv");
  assert.ok(find(ctx.guests, (n) => n.tag === "textarea" && n.readOnly && n.value.startsWith("reference")).length, "the text is shown to copy");
  const downloads = [];
  ctx = await load({ download: async (a) => { downloads.push(a); } });
  await ctx.app.showTab("guests");
  await button(ctx.guests, "Export CSV").handlers.click();
  assert.equal(downloads.length, 1);
  assert.equal(downloads[0].path, "/admin/exports/bookings.csv");
  assert.ok(!ctx.routes.some((r) => r.p === "/admin/exports/bookings.csv"), "download replaces the fetch");
  ctx = await load({ role: "editor" });
  await ctx.app.showTab("guests");
  assert.ok(!button(ctx.guests, "Export CSV") && !find(ctx.guests, (n) => n.id === "desk-csv-panel").length, "no CSV for an editor");
  ctx = await load({ handler: (m, p) => (p === "/admin/exports/bookings.csv" ? reply(413, { error: "too large" }) : null) });
  await ctx.app.showTab("guests");
  await button(ctx.guests, "Export CSV").handlers.click();
  assert.equal(ctx.notice.textContent, "Too many bookings for one file. Narrow the dates.");

  // a venue with its tables set up opens on Today
  ctx = await load({ handler: (m, p) => (p === "/admin/status" ? reply(200, { ok: true, role: "owner", counts: { services: 1, tables: 4 }, currency: "EUR", currency_exp: 2, payments: {} }) : null) });
  assert.equal(ctx.today.hidden, false);
  assert.equal(ctx.routes.at(-1).p, "/admin/desk");

  // the card grid is scoped to the list item: a timeline cell shares the class
  assert.ok(!/(^|[\s,}])\.tb-booking\s*[{,.\s]/m.test(css.replace(/\.tb-seg\.tb-booking/g, "").replace(/li\.tb-booking/g, "")), "unscoped .tb-booking rule would restyle timeline cells");
  assert.ok(/li\.tb-booking \{ display: grid/.test(css));

  console.log("desk_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
