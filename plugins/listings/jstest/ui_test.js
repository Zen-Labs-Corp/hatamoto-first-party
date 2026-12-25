// Run with: node jstest/ui_test.js
// Runs ui/app.js against a minimal DOM stub; no dependencies. Lives outside
// ui/ because everything under ui/ is served.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const src = fs.readFileSync(path.join(__dirname, "..", "ui", "app.js"), "utf8");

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
    this.classList = { toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)) };
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  select() { this.selected = true; }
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

const ITEMS = [
  { id: "e1", name: "4 Orchard Row", schema_slug: "listing", status: "under_offer", market: "sale", price_minor: 42500000, previous_price_minor: 44000000, currency: "GBP", days_listed: 12 },
  { id: "e2", name: "Flat 2, The Maltings", schema_slug: "listing", status: "for_sale", market: "sale", price_minor: 115050, previous_price_minor: null, currency: "GBP", days_listed: 3 },
  { id: "e3", name: "7 Quay Street", schema_slug: "listing", status: "", market: "", price_minor: null, previous_price_minor: null, currency: "GBP", days_listed: 0 },
];
const PAGE = {
  items: ITEMS, total: 14, all: 20, page: 1, per_page: 50, currency: "GBP",
  statuses: ["for_sale", "under_offer"], markets: ["sale", "rent"], last_reconciled: "2027-01-01T10:00:00Z",
};

// load runs the page; respond(method, path, body, query) returns {status, body}.
async function load(respond) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body, query) => {
      routes.push({ method, p, body, query });
      return respond(method, p, body, query);
    },
  };
  const mod = { exports: {} };
  vm.runInContext(src, vm.createContext({ document, hatamoto, module: mod, location: { hash: "" } }));
  await mod.exports.started;
  return { els, routes, api: mod.exports, hatamoto };
}

const same = (got, want, msg) => assert.deepEqual(JSON.parse(JSON.stringify(got)), want, msg);

const ENQ = (over = {}) => ({
  items: [
    { id: 7, submission_id: "s7", form_slug: "enquiry", entity_id: "e1", entry_name: "4 Orchard Row", kind: "viewing", status: "new", confirmed_at: null, staff_mail: "sent", created_at: "2027-01-01T09:12:00Z", found: true, name: "Sam Example", email: "sam@example.com" },
    { id: 8, submission_id: "s8", form_slug: "enquiry", entity_id: null, entry_name: null, kind: "info", status: "booked", confirmed_at: "2027-01-14T10:30:00Z", staff_mail: "unavailable", created_at: "2026-12-20T09:12:00Z", found: false, unknown: false, name: "", email: "" },
  ],
  total: 2, page: 1, per_page: 50, visit_label: "Viewing", time_zone: "UTC", owner_email_set: true, mail_unavailable: false, role: "owner",
  entries: [{ id: "e1", name: "4 Orchard Row" }], counts: {}, ...over,
});

async function mapTab() {
  const doc = {
    geocoder: "nominatim", key_set: false, ua_host: "example.test", queued: 1, waiting: 1, missed: 1, office: "none",
    rows: [
      { entity_id: "e1", name: "4 Orchard Row", state: "queued", attempts: 0, next_at: "2027-01-01T10:00:00Z" },
      { entity_id: "e9", name: "", state: "missed", attempts: 0, next_at: null },
    ],
  };
  const respond = (method, p) => {
    if (p === "/admin/inventory") return reply(200, PAGE);
    if (method === "GET" && p === "/admin/geocode") return reply(200, doc);
    return reply(202, { queued: 1 });
  };
  const ctx = await load(respond);
  assert.equal(ctx.routes.length, 1, "the map loads on the first click only");
  await ctx.els["#tab-map"].handlers.click();
  assert.equal(ctx.routes[1].p, "/admin/geocode");
  assert.equal(ctx.els["#panel-map"].hidden, false);
  assert.ok(ctx.els["#map-geocoder"].textContent.includes("nominatim"));
  assert.ok(ctx.els["#map-geocoder"].textContent.includes("no key"));
  assert.ok(ctx.els["#map-counts"].textContent.includes("1 queued"));
  const rows = ctx.els["#map-rows"].children;
  assert.equal(rows.length, 2);
  assert.deepEqual(rows[0].children.map((c) => textOf(c).trim()).slice(0, 3), ["4 Orchard Row", "Queued", "0"]);
  assert.equal(textOf(rows[1].children[0]).trim(), "e9");
  assert.equal(textOf(rows[1].children[1]).trim(), "Not found");
  await ctx.els["#tab-map"].handlers.click();
  assert.equal(ctx.routes.length, 2, "reopening does not reload");

  const retry = find(rows[0], (n) => n.tag === "button")[0];
  await retry.handlers.click();
  const post = ctx.routes.find((r) => r.method === "POST");
  assert.equal(post.p, "/admin/geocode/e1");
  assert.equal(ctx.els["#notice"].textContent, "Queued 1");
  await ctx.els["#map-queue-all"].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").pop().p, "/admin/geocode/all");
}

async function enquiriesTab() {
  const withEnq = (over, post) => (method, p, body) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, items: [{ ...ITEMS[0], enquiries: 3, booked: 1 }, { ...ITEMS[1], enquiries: 0, booked: 0 }] });
    if (method === "GET" && p === "/admin/enquiries") return reply(200, ENQ(over));
    return post ? post(method, p, body) : reply(200, { ok: true });
  };
  const cellsOf = (row) => row.children.map((c) => textOf(c).trim());

  // tabs: enquiries enabled, alerts hidden until the owner is known; Inventory shows the counts
  const html = fs.readFileSync(path.join(__dirname, "..", "ui", "index.html"), "utf8");
  assert.ok(!/id="tab-enquiries"[^>]*disabled/.test(html));
  assert.ok(/id="tab-alerts"[^>]*\bhidden\b/.test(html) && !/id="tab-alerts"[^>]*disabled/.test(html));
  let ctx = await load(withEnq({}));
  assert.equal(ctx.routes.length, 1, "the list loads on the first click only");
  const inv = ctx.els["#rows"].children.map(cellsOf);
  assert.equal(inv[0][4], "3");
  assert.equal(inv[0][5], "1");
  assert.equal(inv[1][4], "0");
  assert.equal(inv[1][5], "0");
  const withKinds = await load((m, p) => reply(200, { ...PAGE, items: [{ ...ITEMS[0], enquiries: 3, booked: 1, kinds: { site_visit: 1, finance: 2 } }, ITEMS[1]] }));
  const small = find(withKinds.els["#rows"].children[0], (n) => n.tag === "small");
  assert.equal(small.length, 1);
  assert.equal(textOf(small[0]).trim(), "Finance 2, Site visit 1");
  assert.equal(find(withKinds.els["#rows"].children[1], (n) => n.tag === "small").length, 0);

  // first open
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(ctx.routes.length, 2);
  assert.equal(ctx.routes[1].p, "/admin/enquiries");
  same(ctx.routes[1].query, {});
  assert.equal(ctx.els["#panel-enquiries"].hidden, false);
  assert.equal(ctx.els["#panel-inventory"].hidden, true);
  await ctx.els["#tab-inventory"].handlers.click();
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(ctx.routes.length, 2, "reopening does not reload");

  // rows: received, entry, kind, status, visit; then the detail row
  const rows = ctx.els["#enq-rows"].children;
  assert.equal(rows.length, 4);
  const r0 = cellsOf(rows[0]);
  assert.match(r0[0], /\d{1,2} Jan|Today|Yesterday|[A-Z][a-z]{2} \d\d:\d\d/);
  assert.equal(r0[1], "4 Orchard Row");
  assert.equal(r0[2], "Viewing");
  assert.match(r0[4], /Confirm viewing/);
  assert.equal(cellsOf(rows[2])[1], "-");
  assert.equal(cellsOf(rows[2])[2], "Question");
  assert.match(cellsOf(rows[2])[4], /Thu 14 Jan|\d{1,2} Jan/);
  const detail = textOf(rows[1]);
  assert.ok(detail.includes("Sam Example") && detail.includes("sam@example.com"));
  assert.equal(find(rows[1], (n) => n.tag === "input")[0].value, "s7");
  assert.ok(detail.includes("Open Forms > submissions and find this id"));
  assert.ok(textOf(rows[3]).includes("submission no longer kept"));
  assert.ok(textOf(rows[3]).includes("mail not configured"));

  // without a realty kind there are no appointment or viewing words and no book action
  const kindsRows = ENQ().items.slice(0, 1).flatMap((i) => ["finance", "site_visit"].map((kind, n) => ({ ...i, id: 20 + n, kind })));
  const ctxKinds = await load(withEnq({ items: kindsRows, total: 2, kinds: { finance: 2, site_visit: 1 } }));
  await ctxKinds.els["#tab-enquiries"].handlers.click();
  for (const i of [0, 2]) {
    const row = textOf(ctxKinds.els["#enq-rows"].children[i]);
    assert.ok(!/Appointment|[Vv]iewing|Book a time/.test(row), row);
    assert.equal(find(ctxKinds.els["#enq-rows"].children[i].children[4], (n) => n.tag === "button").length, 0);
  }
  assert.equal(textOf(ctxKinds.els["#enq-visit"]).trim(), "Confirmed");
  // a mix keeps the appointment words and the book action for the other kinds
  const mixRows = ["viewing", "finance"].map((kind, n) => ({ ...ENQ().items[0], id: 40 + n, kind }));
  const ctxMix = await load(withEnq({ items: mixRows, total: 2, kinds: { viewing: 1, finance: 1 } }));
  await ctxMix.els["#tab-enquiries"].handlers.click();
  assert.match(cellsOf(ctxMix.els["#enq-rows"].children[2])[4], /Book a time/);
  assert.equal(textOf(ctxMix.els["#enq-visit"]).trim(), "Appointment");
  // realty's own kinds and the empty kind keep "Confirm viewing"
  const realRows = ["", "viewing", "info", "offer"].map((kind, n) => ({ ...ENQ().items[0], id: 30 + n, kind }));
  const ctxOwn = await load(withEnq({ items: realRows, total: 4, kinds: { viewing: 3, info: 1, offer: 1 } }));
  await ctxOwn.els["#tab-enquiries"].handlers.click();
  for (const i of [0, 2, 6]) {
    const c = cellsOf(ctxOwn.els["#enq-rows"].children[i])[4];
    assert.match(c, /Confirm viewing/);
    assert.ok(!/Book a time/.test(c), c);
  }
  // a question books no time
  const qCell = ctxOwn.els["#enq-rows"].children[4].children[4];
  assert.equal(find(qCell, (n) => n.tag === "button").length, 0);
  assert.ok(!/Confirm viewing|Book a time/.test(textOf(qCell)));
  const ctxReal = await load(withEnq({ kinds: { viewing: 3, info: 1, offer: 1 } }));
  await ctxReal.els["#tab-enquiries"].handlers.click();
  assert.equal(textOf(ctxReal.els["#enq-visit"]).trim(), "Viewing");

  // a submission the search did not cover is not labelled as gone
  const unk = ENQ().items.slice(1).map((i) => ({ ...i, unknown: true }));
  const ctxUnk = await load(withEnq({ items: unk, total: 1 }));
  await ctxUnk.els["#tab-enquiries"].handlers.click();
  const unkDetail = textOf(ctxUnk.els["#enq-rows"].children[1]);
  assert.ok(!unkDetail.includes("no longer kept"), unkDetail);
  assert.ok(!/mail not configured/.test(textOf(rows[1])));
  assert.equal(textOf(ctx.els["#enq-visit"]).trim(), "Viewing");

  // pure helpers
  assert.equal(ctx.api.kindLabel("viewing", "Viewing"), "Viewing");
  assert.equal(ctx.api.kindLabel("viewing", "Visit"), "Visit");
  assert.equal(ctx.api.kindLabel("info", "Viewing"), "Question");
  assert.equal(ctx.api.kindLabel("offer", "Viewing"), "Offer");
  assert.equal(ctx.api.kindLabel("", "Viewing"), "-");
  assert.equal(ctx.api.kindLabel("site_visit", "Viewing"), "Site visit");
  assert.equal(ctx.api.humanKind("finance"), "Finance");
  const nowDate = new Date(2027, 0, 20, 12, 0);
  assert.equal(ctx.api.received(new Date(2027, 0, 20, 9, 12).toISOString(), nowDate), "Today 09:12");
  assert.equal(ctx.api.received(new Date(2027, 0, 19, 17, 40).toISOString(), nowDate), "Yesterday 17:40");
  assert.equal(ctx.api.received(new Date(2027, 0, 18, 11, 5).toISOString(), nowDate), "Mon 11:05");
  assert.equal(ctx.api.received(new Date(2027, 0, 13, 11, 5).toISOString(), nowDate), "13 Jan");
  assert.equal(ctx.api.whenLabel(new Date(2027, 0, 14, 10, 30).toISOString()), "Thu 14 Jan 10:30");
  assert.equal(ctx.api.whenLabel("2027-01-14T10:30:00Z", "Australia/Sydney"), "Thu 14 Jan 21:30");
  assert.equal(ctx.api.whenLabel("2027-01-14T10:30:00Z", "UTC"), "Thu 14 Jan 10:30");
  assert.equal(ctx.api.whenLabel(new Date(2027, 0, 14, 10, 30).toISOString(), "No/Such_Zone"), "Thu 14 Jan 10:30");
  assert.equal(ctx.api.STATUS_LABELS.booked, "Booked");
  assert.equal(ctx.api.hasRealty({ kinds: { finance: 1 }, items: [] }), false);
  assert.equal(ctx.api.hasRealty({ kinds: { info: 1 } }), true);
  assert.equal(ctx.api.hasRealty({ kinds: {}, items: [{ kind: "" }] }), true);
  assert.match(textOf(find(rows[2], (n) => n.tag === "select")[0]), /Appointment booked/);
  assert.match(textOf(find(ctxKinds.els["#enq-rows"].children[0], (n) => n.tag === "select")[0]), /Booked/);
  assert.ok(!/Appointment/.test(textOf(find(ctxKinds.els["#enq-rows"].children[0], (n) => n.tag === "select")[0])));

  // status change posts and reloads
  const sel = find(rows[0], (n) => n.tag === "select")[0];
  sel.value = "contacted";
  await sel.handlers.change();
  let last = ctx.routes.filter((r) => r.method === "POST").at(-1);
  assert.equal(last.p, "/admin/enquiries/7/status");
  same(last.body, { status: "contacted" });
  assert.equal(ctx.routes.at(-1).method, "GET");

  // confirm: reveal the field, save posts an offset time and reports the mail
  ctx = await load(withEnq({}, (m, p) => reply(200, { ok: true, confirm_mail: "none", ics_link: false })));
  await ctx.els["#tab-enquiries"].handlers.click();
  const visitCellNode = ctx.els["#enq-rows"].children[0].children[4];
  find(visitCellNode, (n) => n.tag === "button")[0].handlers.click();
  const when = find(visitCellNode, (n) => n.tag === "input")[0];
  assert.equal(when.type, "datetime-local");
  await find(visitCellNode, (n) => n.tag === "button")[0].handlers.click();
  assert.equal(ctx.els["#notice"].textContent, "Pick a date and time.");
  when.value = "2027-01-14T10:30";
  await find(visitCellNode, (n) => n.tag === "button")[0].handlers.click();
  last = ctx.routes.filter((r) => r.method === "POST").at(-1);
  assert.equal(last.p, "/admin/enquiries/7/confirm");
  same(last.body, { at: "2027-01-14T10:30" });
  assert.equal(ctx.els["#notice"].textContent, "Saved; no valid address to mail; set the site address for the calendar link");

  for (const [mail, text] of [["sent", "Confirmation sent"], ["unavailable", "Saved; mail is not configured"]]) {
    ctx = await load(withEnq({}, () => reply(200, { ok: true, confirm_mail: mail, ics_link: true })));
    await ctx.els["#tab-enquiries"].handlers.click();
    const cellNode = ctx.els["#enq-rows"].children[0].children[4];
    find(cellNode, (n) => n.tag === "button")[0].handlers.click();
    find(cellNode, (n) => n.tag === "input")[0].value = "2027-01-14T10:30";
    await find(cellNode, (n) => n.tag === "button")[0].handlers.click();
    assert.equal(ctx.els["#notice"].textContent, text);
  }

  // a custom visit label changes the head and the button
  ctx = await load(withEnq({ visit_label: "Visit" }));
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(textOf(ctx.els["#enq-visit"]).trim(), "Visit");
  assert.match(cellsOf(ctx.els["#enq-rows"].children[0])[2], /Visit/);
  assert.match(cellsOf(ctx.els["#enq-rows"].children[0])[4], /Confirm visit/);

  // notices
  assert.equal(ctx.els["#enq-notice"].hidden, true);
  ctx = await load(withEnq({ owner_email_set: false, mail_unavailable: true }));
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(ctx.els["#enq-notice"].hidden, false);
  assert.match(ctx.els["#enq-notice"].textContent, /Set the owner address in Settings/);
  assert.match(ctx.els["#enq-notice"].textContent, /Mail is not configured/);

  // CSV: a field for the owner with the filters, nothing for an editor
  ctx = await load(withEnq({}));
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(ctx.els["#enq-export"].hidden, false);
  ctx.els["#enq-status"].value = "new";
  await ctx.els["#enq-status"].handlers.change();
  same(ctx.routes.at(-1).query, { status: "new" });
  ctx.els["#enq-export"].handlers.click();
  const field = find(ctx.els["#enq-csv"], (n) => n.tag === "input")[0];
  assert.equal(field.value, "/api/v1/p/listings/admin/enquiries.csv?status=new");
  assert.equal(ctx.els["#enq-csv"].hidden, false);
  ctx = await load(withEnq({ role: "editor" }));
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(ctx.els["#enq-export"].hidden, true);
  ctx.els["#enq-export"].handlers.click();
  assert.equal(find(ctx.els["#enq-csv"], (n) => n.tag === "input").length, 0);

  // kind select: options by count then id, the filter goes to the list and the CSV path
  ctx = await load(withEnq({ kinds: { site_visit: 2, finance: 5 } }));
  await ctx.els["#tab-enquiries"].handlers.click();
  const kindOpts = ctx.els["#enq-kind"].children.map((o) => [o.value, o.textContent]);
  same(kindOpts, [["", "All kinds"], ["finance", "Finance (5)"], ["site_visit", "Site visit (2)"]]);
  ctx.els["#enq-kind"].value = "finance";
  await ctx.els["#enq-kind"].handlers.change();
  same(ctx.routes.at(-1).query, { kind: "finance" });
  assert.equal(ctx.els["#enq-kind"].value, "finance");
  ctx.els["#enq-export"].handlers.click();
  assert.equal(find(ctx.els["#enq-csv"], (n) => n.tag === "input")[0].value, "/api/v1/p/listings/admin/enquiries.csv?kind=finance");

  // an error reply shows a notice and does not throw
  ctx = await load((m, p) => (p === "/admin/inventory" ? reply(200, PAGE) : reply(503, { ok: false, error: "unavailable" })));
  await ctx.els["#tab-enquiries"].handlers.click();
  assert.equal(ctx.els["#notice"].textContent, "unavailable");
  assert.ok(ctx.els["#notice"].classes.has("error"));
}

const ALERTS = {
  rows: [
    { id: 4, email: "j***@example.com", title: "2+ bed, £200k-£500k", frequency: "daily", status: "active", created_at: "2026-12-20T09:12:00Z", confirmed_at: "2026-12-20T09:15:00Z", last_sent_at: null },
    { id: 3, email: "s***@example.com", title: "All entries", frequency: "instant", status: "pending", created_at: "2026-12-21T09:12:00Z", confirmed_at: null, last_sent_at: null },
  ],
  total: 2, page: 1, per_page: 50, counts: { pending: 1, active: 1 },
};

async function alertsTab() {
  const respond = (role, post) => (method, p, body) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, role });
    if (method === "GET" && p === "/admin/alerts") return reply(200, ALERTS);
    return post ? post(method, p, body) : reply(204, {});
  };
  // the tab is shown to the owner only
  let ctx = await load(respond("editor"));
  assert.equal(ctx.els["#tab-alerts"].hidden, true);
  ctx = await load(respond("owner"));
  assert.equal(ctx.els["#tab-alerts"].hidden, false);
  assert.equal(ctx.routes.length, 1, "the list loads on the first click only");
  await ctx.els["#tab-alerts"].handlers.click();
  assert.equal(ctx.routes[1].p, "/admin/alerts");
  assert.equal(ctx.els["#panel-alerts"].hidden, false);
  assert.equal(ctx.els["#panel-inventory"].hidden, true);
  assert.equal(textOf(ctx.els["#alerts-counts"]).trim(), "1 active, 1 waiting for confirmation");
  const rows = ctx.els["#alerts-rows"].children.map((r) => r.children.map((c) => textOf(c).trim()));
  assert.equal(rows.length, 2);
  assert.equal(rows[0][0], "j***@example.com");
  assert.equal(rows[0][1], "2+ bed, £200k-£500k");
  assert.equal(rows[0][2], "Daily");
  assert.equal(rows[1][3], "Pending");
  assert.equal(rows[0][6], "-");

  // Delete posts and reloads
  const del = find(ctx.els["#alerts-rows"].children[0], (n) => n.tag === "button")[0];
  await del.handlers.click();
  const last = ctx.routes.filter((r) => r.method === "POST").at(-1);
  assert.equal(last.p, "/admin/alerts/4/delete");
  assert.equal(ctx.routes.at(-1).p, "/admin/alerts");
  assert.equal(ctx.els["#notice"].textContent, "Alert deleted");

  // an empty list and an error
  ctx = await load((m, p) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : reply(200, { rows: [], total: 0, counts: {}, per_page: 50 })));
  await ctx.els["#tab-alerts"].handlers.click();
  assert.ok(textOf(ctx.els["#alerts-rows"]).includes("No alerts yet."));
  ctx = await load((m, p) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : reply(503, { ok: false, error: "unavailable" })));
  await ctx.els["#tab-alerts"].handlers.click();
  assert.equal(ctx.els["#notice"].textContent, "unavailable");
}

const CLAIMS = {
  rows: [
    { id: 5, entity_id: "e1", entry: "Entry One", email: "d••••@example.org", method: "manual", status: "waiting", note: "<b>Owner</b> since 2019", auto: false },
  ],
  total: 1, page: 1, per_page: 50, counts: { waiting: 1, approved: 2, rejected: 0 },
};

async function claimsTab() {
  const respond = (role, post) => (method, p, body, query) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, role });
    if (method === "GET" && p === "/admin/claims") return reply(200, CLAIMS);
    if (method === "GET" && p === "/admin/contributors") return reply(200, { rows: [{ id: 9, email: "j••••@example.com", created_at: "2026-12-20T09:12:00Z", last_signin_at: null, claims: 2 }], total: 1, per_page: 50 });
    return post ? post(method, p, body) : reply(200, { ok: true });
  };
  const html = fs.readFileSync(path.join(__dirname, "..", "ui", "index.html"), "utf8");
  assert.ok(/id="tab-claims"[^>]*\bhidden\b/.test(html) && /id="tab-contributors"[^>]*\bhidden\b/.test(html));
  let ctx = await load(respond("editor"));
  assert.equal(ctx.els["#tab-claims"].hidden, true);
  assert.equal(ctx.els["#tab-contributors"].hidden, true);
  ctx = await load(respond("owner"));
  assert.equal(ctx.els["#tab-claims"].hidden, false);
  assert.equal(ctx.routes.length, 1, "the list loads on the first click only");
  await ctx.els["#tab-claims"].handlers.click();
  assert.equal(ctx.routes[1].p, "/admin/claims");
  same(ctx.routes[1].query, { status: "waiting" });
  assert.equal(ctx.els["#panel-claims"].hidden, false);
  assert.equal(textOf(ctx.els["#claims-switch"]).replace(/\s+/g, " ").trim(), "Waiting 1 Approved 2 Rejected 0");

  // waiting: note as text, Approve and Reject
  const cells = (row) => row.children.map((c) => textOf(c).replace(/\s+/g, " ").trim());
  const waiting = ctx.els["#claims-rows"].children[0];
  assert.deepEqual(cells(waiting).slice(0, 4), ["Entry One", "d••••@example.org", "Manual", "<b>Owner</b> since 2019"]);
  assert.deepEqual(find(waiting, (n) => n.tag === "button").map((b) => b.textContent), ["Approve", "Reject"]);
  await find(waiting, (n) => n.tag === "button")[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/claims/5/approve");
  assert.equal(ctx.routes.at(-1).p, "/admin/claims");
  assert.equal(ctx.els["#notice"].textContent, "Claim approved");

  // approved: automatic shows the words and no note; manual has Revoke and Transfer only
  const auto = ctx.api.claimRow({ id: 6, entity_id: "e1", entry: "", email: "a••••@example.org", method: "listed_code", status: "approved", note: "", auto: true });
  assert.deepEqual(cells(auto).slice(0, 5), ["e1", "a••••@example.org", "Code to listed email \u2713", "-", "approved automatically Revoke Transfer"]);
  const manual = ctx.api.claimRow({ id: 7, entity_id: "e1", entry: "E", email: "a••••@example.org", method: "domain_code", status: "approved", note: "", auto: false });
  assert.equal(cells(manual)[2], "Code to website domain \u2713");
  assert.ok(!cells(manual)[4].includes("automatically"));
  assert.equal(cells(ctx.api.claimRow({ id: 8, entity_id: "e", email: "x", method: "manual", status: "revoked", note: "" }))[4], "Revoked");

  // Transfer asks in the page first and posts only after Yes
  const before = ctx.routes.length;
  const transfer = find(manual, (n) => n.tag === "button").find((b) => b.textContent === "Transfer");
  transfer.handlers.click();
  assert.equal(ctx.routes.length, before, "no request before the answer");
  assert.ok(textOf(manual).includes("Make this the only manager of the entry?"));
  await find(manual, (n) => n.tag === "button").find((b) => b.textContent === "Yes").handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/claims/7/transfer");
  find(manual, (n) => n.tag === "button").find((b) => b.textContent === "Cancel");

  // the status switch asks for that tab
  await find(ctx.els["#claims-switch"], (n) => n.tag === "button")[1].handlers.click();
  same(ctx.routes.at(-1).query, { status: "approved" });

  // an error is shown
  ctx = await load((m, p) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : reply(409, { ok: false, error: "This claim changed; reload." })));
  await ctx.els["#tab-claims"].handlers.click();
  assert.equal(ctx.els["#notice"].textContent, "This claim changed; reload.");

  // contributors: delete asks first
  ctx = await load(respond("owner"));
  await ctx.els["#tab-contributors"].handlers.click();
  assert.equal(ctx.routes[1].p, "/admin/contributors");
  const row = ctx.els["#contributors-rows"].children[0];
  assert.deepEqual(cells(row).slice(0, 4), ["j••••@example.com", cells(row)[1], "-", "2"]);
  find(row, (n) => n.tag === "button")[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").length, 0);
  await find(row, (n) => n.tag === "button").find((b) => b.textContent === "Yes").handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/contributors/9/delete");
  assert.equal(ctx.els["#notice"].textContent, "Account deleted");
}

async function suggestTabs() {
  const EDITS = (over = {}) => ({
    edits_on: true, counts: { open: 1, done: 0 }, page: 1, more: false,
    rows: [{ id: 4, entity_id: "e1", entry: "Corran & Daughters", email: "o••@example.com", status: "open", created_at: "2027-01-01T09:12:00Z",
      diff: [{ field: "phone", label: "Phone", current: "01632 960000", suggested: "01632 960111" }], payload: "PAYLOAD-4" }],
    ...over,
  });
  const SUBS = {
    counts: { open: 1, done: 0 }, page: 1, more: false,
    rows: [{ id: 9, name: "New Bakery", email: "s••@example.com", status: "open", created_at: "2027-01-01T09:12:00Z",
      attrs: [{ label: "Postcode", value: "AB1 2CD" }], duplicate: { entity: "e1", name: "Corran & Daughters", edit: true }, payload: "PAYLOAD-9" }],
  };
  const respond = (role, edits, post) => (method, p, body) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, role });
    if (method === "GET" && p === "/admin/suggestions") return reply(200, edits);
    if (method === "GET" && p === "/admin/submissions") return reply(200, SUBS);
    return post ? post(method, p, body) : reply(200, { ok: true });
  };
  const html = fs.readFileSync(path.join(__dirname, "..", "ui", "index.html"), "utf8");
  assert.ok(/id="tab-edits"[^>]*\bhidden\b/.test(html) && /id="tab-submissions"[^>]*\bhidden\b/.test(html));

  // (1) the owner sees both tabs, an editor does not
  let ctx = await load(respond("editor", EDITS()));
  assert.equal(ctx.els["#tab-edits"].hidden, true);
  assert.equal(ctx.els["#tab-submissions"].hidden, true);
  ctx = await load(respond("owner", EDITS()));
  assert.equal(ctx.els["#tab-edits"].hidden, false);
  assert.equal(ctx.els["#tab-submissions"].hidden, false);

  // (2) Stage runs the input first, then posts; cancelled posts nothing
  const stage = (c) => find(c.els["#edits-rows"].children[0], (n) => n.tag === "button" && n.textContent === "Stage for review")[0];
  const runs = [];
  ctx = await load(respond("owner", EDITS()));
  await ctx.els["#tab-edits"].handlers.click();
  assert.equal(textOf(ctx.els["#edits-rows"].children[0]).includes("- Phone: 01632 960000"), true);
  assert.equal(textOf(ctx.els["#edits-rows"].children[0]).includes("+ Phone: 01632 960111"), true);
  assert.equal(ctx.els["#edits-off"].hidden, true);
  const hat = ctx.hatamoto;
  hat.runInputs = async (name, vals) => { runs.push([name, vals]); return { ok: true }; };
  await stage(ctx).handlers.click();
  same(runs, [["stage_suggestion", { payload: "PAYLOAD-4" }]]);
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/suggestions/4/stage");
  same(ctx.routes.filter((r) => r.method === "POST").at(-1).query, { v: "2027-01-01T09:12:00Z" }, "stage names the version the owner saw");
  assert.equal(ctx.els["#notice"].textContent, ctx.api.STRINGS.staged);
  hat.runInputs = async () => "cancelled";
  const before = ctx.routes.length;
  await stage(ctx).handlers.click();
  assert.equal(ctx.routes.length, before, "cancelled starts nothing");
  hat.runInputs = async () => { throw new Error("old core"); };
  await stage(ctx).handlers.click();
  assert.equal(ctx.els["#notice"].textContent, ctx.api.STRINGS.runFailed);
  assert.equal(ctx.routes.length, before);

  // (3) edits off: no Stage, a note, Open in editor reaches the host
  ctx = await load(respond("owner", EDITS({ edits_on: false, rows: [{ ...EDITS().rows[0], payload: undefined }] })));
  const opened = [];
  ctx.hatamoto.openAdmin = (a) => { opened.push(a); return Promise.resolve({ ok: true }); };
  await ctx.els["#tab-edits"].handlers.click();
  assert.equal(ctx.els["#edits-off"].hidden, false);
  assert.equal(ctx.els["#edits-off"].textContent, ctx.api.STRINGS.editsOff);
  const row = ctx.els["#edits-rows"].children[0];
  assert.equal(find(row, (n) => n.tag === "button" && n.textContent === "Stage for review").length, 0);
  find(row, (n) => n.tag === "button" && n.textContent === "Open in editor")[0].handlers.click();
  same(opened, [{ screen: "entity.edit", id: "e1" }]);

  // (4) Mark declined needs a note
  ctx = await load(respond("owner", EDITS()));
  await ctx.els["#tab-edits"].handlers.click();
  find(ctx.els["#edits-rows"].children[0], (n) => n.tag === "button" && n.textContent === "Mark declined")[0].handlers.click();
  const box = ctx.els["#edits-rows"].children[0];
  const note = find(box, (n) => n.tag === "textarea")[0];
  assert.equal(note.maxLength, 1000);
  const confirm = find(box, (n) => n.tag === "button" && n.textContent === "Mark declined")[0];
  const posts = () => ctx.routes.filter((r) => r.method === "POST");
  note.value = "   ";
  await confirm.handlers.click();
  assert.equal(posts().length, 0);
  note.value = "Not accurate";
  await confirm.handlers.click();
  same(posts().at(-1).body, { note: "Not accurate" });
  assert.equal(posts().at(-1).p, "/admin/suggestions/4/decline");

  // (5) a submission shows the duplicate hint
  ctx = await load(respond("owner", EDITS()));
  await ctx.els["#tab-submissions"].handlers.click();
  assert.equal(ctx.routes.at(-1).p, "/admin/submissions");
  const sub = ctx.els["#subs-rows"].children[0];
  assert.ok(textOf(sub).includes("Same as Corran & Daughters"));
  assert.ok(textOf(sub).includes("Postcode: AB1 2CD"));
  assert.equal(find(sub, (n) => n.tag === "button" && n.textContent === "Stage for review").length, 1);

  // (6) Waiting for you: Approve, Stage with all payload parts, Reject
  const WAIT = { count: 2, page: 1, more: false, rows: [
    { id: 5, name: "Night baker", contributor: "j\u2022\u2022\u2022\u2022@example.com", reason: "first_post", state: "waiting_review", can_queue: true, attrs: [] },
    { id: 6, name: "Link post", contributor: "k\u2022\u2022\u2022\u2022@example.com", reason: "link", state: "waiting_review", can_queue: false, attrs: [], payload: ["P1", "P2"] },
  ] };
  ctx = await load((method, p, body, query) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : method === "GET" && query && query.view === "posts" ? reply(200, WAIT) : reply(200, { ok: true })));
  assert.equal(ctx.els["#tab-waiting"].hidden, false);
  await ctx.els["#tab-waiting"].handlers.click();
  assert.equal(ctx.els["#tab-waiting"].textContent, "Waiting for you (2)");
  const wrows = ctx.els["#waiting-rows"].children;
  assert.ok(textOf(wrows[0]).includes("first entry"));
  await find(wrows[0], (n) => n.tag === "button" && n.textContent === "Approve")[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/submissions/5/post_approve");
  assert.equal(find(wrows[1], (n) => n.tag === "button" && n.textContent === "Approve").length, 0);
  const wruns = [];
  ctx.hatamoto.runInputs = async (name, vals) => { wruns.push([name, vals]); return { ok: true }; };
  await find(ctx.els["#waiting-rows"].children[1], (n) => n.tag === "button" && n.textContent === "Stage for review")[0].handlers.click();
  same(wruns, [["stage_suggestion", { payload: "P1", payload_2: "P2" }]]);
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/submissions/6/post_stage");
  await find(ctx.els["#waiting-rows"].children[1], (n) => n.tag === "button" && n.textContent === "Reject")[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/submissions/6/post_reject");
}

async function placementTabs() {
  const at = new Date("2027-01-01T12:00:00");
  const base = { id: 1, entry: "Paid Cafe", entity_id: "e1", plan: "Cafes", scope_id: "cafes", slot: 1, spots: 3, comp: false, amount_minor: 2900, currency: "GBP", hold_until: null, starts_at: null, ends_at: null, paid_not_placed: false, refundable: false };
  const cellsOf = (row) => row.children.map((c) => textOf(c).trim());
  const ctx0 = await load(() => reply(200, PAGE));
  const { featuredRow, priceToMinor } = ctx0.api;
  const buttons = (row) => find(row, (n) => n.tag === "button").map((b) => b.textContent);

  const active = cellsOf(featuredRow({ ...base, status: "active", starts_at: "2026-12-26T12:00:00", ends_at: "2027-01-06T12:00:00", refundable: true }, at));
  assert.deepEqual(active, ["Paid Cafe", "cafes 1/3", "26 Dec to 6 Jan", "\u00a329", "ends in 5 d", "Refund  Cancel"]);
  assert.deepEqual(buttons(featuredRow({ ...base, status: "active", ends_at: "2027-01-06T12:00:00Z", refundable: true }, at)), ["Refund", "Cancel"]);

  const until = new Date(at.getTime() + 30 * 60000);
  const held = cellsOf(featuredRow({ ...base, status: "held", slot: 2, hold_until: until.toISOString() }, at));
  assert.equal(held[4], `checkout frees ${String(until.getHours()).padStart(2, "0")}:${String(until.getMinutes()).padStart(2, "0")}`);
  assert.equal(held[2], "held 30 min");
  assert.deepEqual(buttons(featuredRow({ ...base, status: "held", hold_until: until.toISOString() }, at)), ["Cancel"]);

  const comp = cellsOf(featuredRow({ ...base, status: "active", scope_id: "site", comp: true, amount_minor: 0, starts_at: "2026-12-26T12:00:00Z", ends_at: "2027-01-06T12:00:00Z" }, at));
  assert.equal(comp[3], "comp");
  assert.equal(comp[1], "Site front page 1/3");

  const notPlaced = featuredRow({ ...base, status: "cancelled", paid_not_placed: true, refundable: true }, at);
  assert.equal(cellsOf(notPlaced)[4], "paid, not placed");
  assert.deepEqual(buttons(notPlaced), ["Refund"]);
  const refund = find(notPlaced, (n) => n.tag === "button")[0];
  assert.equal(refund.handlers.click !== undefined, true);

  assert.equal(priceToMinor("29.00"), 2900);
  assert.equal(priceToMinor("29"), 2900);
  assert.equal(priceToMinor("0.5"), 50);
  assert.equal(priceToMinor("abc"), null);
  assert.equal(priceToMinor("0"), null);
  assert.equal(priceToMinor("1.234"), null);

  // the tabs load on click, show the notes, the counts and the revenue line
  const doc = (over = {}) => ({ rows: [{ ...base, status: "active", refundable: true, ends_at: "2027-01-06T12:00:00Z", starts_at: "2026-12-26T12:00:00Z" }], total: 1, per_page: 50, page: 1, counts: { active: 7, ending: 2, held: 1 }, revenue: [{ currency: "GBP", amount_minor: 41200, count: 14 }], test_mode: false, stripe_ready: true, ...over });
  const plansDoc = { plans: [{ id: 4, title: "Cafes", scope_kind: "category", scope_ids: ["cafes"], days: 30, price_minor: 2900, currency: "GBP", spots: 3, active: true, live: 1 }] };
  const respond = (over) => (method, p, body) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, role: "owner" });
    if (method === "GET" && p === "/admin/placements") return reply(200, doc(over));
    if (method === "GET" && p === "/admin/plans") return reply(200, plansDoc);
    return reply(200, { ok: true, id: 9 });
  };
  let ctx = await load(respond({ test_mode: true, stripe_ready: false }));
  assert.equal(ctx.routes.filter((r) => r.p === "/admin/placements").length, 0, "nothing loads before the click");
  assert.equal(ctx.els["#tab-featured"].hidden, false);
  assert.equal(ctx.els["#tab-plans"].hidden, false);
  await ctx.els["#tab-featured"].handlers.click();
  assert.equal(ctx.els["#panel-featured"].hidden, false);
  assert.ok(textOf(ctx.els["#featured-notes"]).includes("Stripe test mode is on."));
  assert.ok(textOf(ctx.els["#featured-notes"]).includes("Stripe keys are not set"));
  assert.equal(ctx.els["#featured-summary"].textContent, "Active 7 \u00b7 Ending soon 2 \u00b7 Held 1");
  assert.match(ctx.els["#featured-revenue"].textContent, /^\w+: \u00a3412 from 14 spots$/);
  assert.equal(ctx.els["#featured-rows"].children.length, 1);
  const exportBtn = find(ctx.els["#featured-switch"], (n) => n.tag === "button" && n.textContent === "Export CSV")[0];
  exportBtn.handlers.click();
  assert.equal(find(ctx.els["#featured-csv"], (n) => n.tag === "input")[0].value, "/api/v1/p/listings/admin/placements.csv");
  assert.equal(ctx.els["#featured-csv"].hidden, false);

  ctx = await load(respond({}));
  await ctx.els["#tab-featured"].handlers.click();
  assert.equal(textOf(ctx.els["#featured-notes"]).trim(), "", "no note when test mode is off and Stripe is ready");

  // comp: plan select, scope id, entry id
  const compBox = find(ctx.els["#featured-comp"], (n) => n.tag === "div")[0];
  const [planSel, scope, entry] = [["select"], ["input"], ["input"]].map((x, i) => find(compBox, (n) => n.tag === x[0])[i === 2 ? 1 : 0]);
  assert.equal(planSel.children.length, 1);
  scope.value = "cafes";
  entry.value = "e2";
  planSel.value = "4";
  await find(compBox, (n) => n.tag === "button")[0].handlers.click();
  const post = ctx.routes.find((r) => r.method === "POST");
  assert.equal(post.p, "/admin/placements");
  same(post.body, { plan_id: 4, scope_id: "cafes", entity_id: "e2" });

  // plans: a row, the form, price in major units becomes minor units
  await ctx.els["#tab-plans"].handlers.click();
  assert.equal(ctx.els["#panel-plans"].hidden, false);
  assert.deepEqual(cellsOf(ctx.els["#plans-rows"].children[0]).slice(0, 5), ["Cafes", "Category: cafes", "30", "\u00a329", "1/3"]);
  const form = find(ctx.els["#plans-form"], (n) => n.fields)[0];
  const f = form.fields;
  f.title.value = "Bars";
  f.kind.value = "area";
  f.ids.value = "a1, a2";
  f.price.value = "29.00";
  f.currency.value = "gbp";
  await f.save.handlers.click();
  const saved = ctx.routes.filter((r) => r.method === "POST" && r.p === "/admin/plans").pop();
  same(saved.body, { plan: { id: 0, title: "Bars", scope_kind: "area", scope_ids: ["a1", "a2"], days: 30, price_minor: 2900, currency: "GBP", spots: 3, active: true } });
  f.price.value = "x";
  const before = ctx.routes.length;
  await f.save.handlers.click();
  assert.equal(ctx.routes.length, before, "a bad price posts nothing");
  assert.equal(ctx.els["#notice"].classes.has("error"), true);
  f.kind.value = "site";
  f.price.value = "5";
  await f.save.handlers.click();
  same(ctx.routes.filter((r) => r.method === "POST" && r.p === "/admin/plans").pop().body.plan.scope_ids, []);
  const del = find(ctx.els["#plans-rows"].children[0], (n) => n.tag === "button");
  assert.equal(del.length >= 1, true);

  // the placement tabs stay hidden from an editor
  ctx = await load((m, p) => reply(200, { ...PAGE, role: "editor" }));
  assert.equal(ctx.els["#tab-featured"].hidden, true);
  assert.equal(ctx.els["#tab-plans"].hidden, true);
  const html = fs.readFileSync(path.join(__dirname, "..", "ui", "index.html"), "utf8");
  assert.ok(/id="tab-featured"[^>]*\bhidden\b/.test(html) && /id="tab-plans"[^>]*\bhidden\b/.test(html));
}

const REVIEWS = {
  rows: [{ id: 3, entity_id: "e1", entry: "Hollins Plumbing", stars: 4, body: "<b>Quick</b> and tidy", month: "2026-11", name: "J. Whitley", email: "j***@example.com" }],
  total: 1, page: 1, per_page: 20,
};
const REPORTS = {
  rows: [
    { id: 8, target: "review", reason: "fake", details: "Not a customer", from_manager: true, reporter: "p***@example.com", status: "open", stars: 1, name: "J. Whitley", entry: "Hollins Plumbing", text: "Terrible." },
    { id: 9, target: "reply", reason: "offensive", details: "", from_manager: false, reporter: "q***@example.com", status: "asked", stars: 3, name: "Sam", entry: "Cedar Hall", text: "We disagree." },
  ],
  total: 2, page: 1, per_page: 20, counts: { open: 2, decided: 1 },
};

async function reviewsAndReportsTabs() {
  const respond = (role, post) => (method, p, body) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, role });
    if (method === "GET" && p === "/admin/reviews") return reply(200, REVIEWS);
    if (method === "GET" && p === "/admin/reports") return reply(200, REPORTS);
    return post ? post(method, p, body) : reply(200, { ok: true });
  };
  const cells = (n) => textOf(n).replace(/\s+/g, " ").trim();
  let ctx = await load(respond("editor"));
  assert.equal(ctx.els["#tab-reviews"].hidden, true);
  assert.equal(ctx.els["#tab-reports"].hidden, true);
  ctx = await load(respond("owner"));
  assert.equal(ctx.els["#tab-reviews"].hidden, false);
  assert.equal(ctx.els["#tab-reports"].hidden, false);

  // Reviews: the row, the body as text, Publish at once, Remove after the reasons
  await ctx.els["#tab-reviews"].handlers.click();
  assert.equal(ctx.routes.at(-1).p, "/admin/reviews");
  const item = ctx.els["#reviews-rows"].children[0];
  assert.ok(cells(item).startsWith("\u2605\u2605\u2605\u2605\u2606 J. Whitley on Hollins Plumbing \u00b7 2026-11"));
  assert.ok(cells(item).includes("<b>Quick</b> and tidy"));
  await find(item, (n) => n.tag === "button").find((b) => b.textContent === "Publish").handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/reviews/3/publish");
  assert.equal(ctx.els["#notice"].textContent, "Review published");
  const posts = () => ctx.routes.filter((r) => r.method === "POST").length;
  const before = posts();
  find(item, (n) => n.tag === "button").find((b) => b.textContent.startsWith("Remove")).handlers.click();
  assert.equal(posts(), before, "no request before the reasons");
  const input = find(item, (n) => n.tag === "input")[0];
  input.value = "too short";
  await find(item, (n) => n.tag === "button").find((b) => b.textContent.startsWith("Remove")).handlers.click();
  assert.equal(posts(), before, "short reasons are not sent");
  assert.ok(ctx.els["#notice"].classes.has("error"));
  input.value = "The text is about another place.";
  await find(item, (n) => n.tag === "button").find((b) => b.textContent.startsWith("Remove")).handlers.click();
  const last = ctx.routes.filter((r) => r.method === "POST").at(-1);
  assert.equal(last.p, "/admin/reviews/3/remove");
  same(last.body, { reasons: "The text is about another place." });
  assert.equal(ctx.els["#notice"].textContent, "Review removed");

  // Reports: the Client view line, the three buttons, the quote
  ctx = await load(respond("owner"));
  await ctx.els["#tab-reports"].handlers.click();
  assert.equal(ctx.routes.at(-1).p, "/admin/reports");
  same(ctx.routes.at(-1).query, { status: "open" });
  assert.equal(cells(ctx.els["#reports-switch"]), "Open 2 Decided 1");
  const open = ctx.els["#reports-rows"].children[0];
  assert.ok(cells(open).startsWith('\u2605\u2606\u2606\u2606\u2606 J. Whitley on Hollins Plumbing \u00b7 reported by the business: "Not a customer"'));
  assert.ok(cells(open).includes("Review: Terrible."));
  assert.deepEqual(find(open, (n) => n.tag === "button").map((b) => b.textContent), ["Keep, tell both why", "Ask the reviewer for proof", "Remove, tell both why"]);
  const asked = ctx.els["#reports-rows"].children[1];
  assert.ok(cells(asked).includes("reported by a visitor: \"Offensive\""));
  assert.ok(cells(asked).includes("Reply: We disagree."));
  assert.deepEqual(find(asked, (n) => n.tag === "button").map((b) => b.textContent), ["Keep, tell both why", "Remove, tell both why"]);

  // ask-proof posts at once; keep and remove need the reasons
  await find(open, (n) => n.tag === "button").find((b) => b.textContent === "Ask the reviewer for proof").handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/reports/8/ask-proof");
  assert.equal(ctx.els["#notice"].textContent, "The reviewer was asked for proof");
  find(open, (n) => n.tag === "button").find((b) => b.textContent === "Keep, tell both why").handlers.click();
  find(open, (n) => n.tag === "input")[0].value = "The visit is documented.";
  await find(open, (n) => n.tag === "button").find((b) => b.textContent === "Keep, tell both why").handlers.click();
  const keep = ctx.routes.filter((r) => r.method === "POST").at(-1);
  assert.equal(keep.p, "/admin/reports/8/keep");
  same(keep.body, { reasons: "The visit is documented." });
  await find(ctx.els["#reports-switch"], (n) => n.tag === "button")[1].handlers.click();
  same(ctx.routes.at(-1).query, { status: "decided" });

  // a decided report shows its reasons; a 409 is shown as returned
  assert.ok(cells(ctx.api.reportItem({ id: 1, target: "review", reason: "fake", details: "", from_manager: false, status: "kept", reasons: "Documented.", stars: 5, name: "A", entry: "E", text: "t" })).includes("Kept: Documented."));
  ctx = await load((m, p, b) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : m === "GET" ? reply(200, REPORTS) : reply(409, { ok: false, error: "This report changed; reload." })));
  await ctx.els["#tab-reports"].handlers.click();
  await find(ctx.els["#reports-rows"].children[0], (n) => n.tag === "button").find((b) => b.textContent === "Ask the reviewer for proof").handlers.click();
  assert.equal(ctx.els["#notice"].textContent, "This report changed; reload.");
  ctx = await load((m, p) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : reply(200, { rows: [], total: 0, counts: {}, per_page: 20 })));
  await ctx.els["#tab-reviews"].handlers.click();
  assert.ok(textOf(ctx.els["#reviews-rows"]).includes("No review waits for a check."));
  await ctx.els["#tab-reports"].handlers.click();
  assert.ok(textOf(ctx.els["#reports-rows"]).includes("No reports here."));
}

async function salesTab() {
  const respond = (method, p, body, query) => {
    if (p === "/admin/inventory") return reply(200, { ...PAGE, role: "owner" });
    if (method === "GET" && p === "/admin/plans") {
      return reply(200, { plans: [{ id: 3, title: "Five entries", price_minor: 9900, currency: "GBP", credits: 5, days: 30, featured_days: 0, active: true, sort: 1, sold: 4 }],
        revenue: [{ currency: "GBP", amount_minor: 39600, count: 4 }], live: 61, featured: 9, stripe_ready: true, test_mode: false });
    }
    if (method === "GET" && p === "/admin/placements") {
      return reply(200, { rows: [{ id: 8, created_at: "2027-01-01T09:00:00Z", paid_at: "2027-01-01T09:05:00Z", plan: "Five entries", status: "paid", paid_minor: 9900, currency: "GBP", credits: 5, used: 2 }], total: 1, per_page: 50 });
    }
    if (method === "GET" && p === "/admin/contributors") return reply(200, { rows: [{ id: 9, email: "j@example.com", created_at: "2026-12-20T09:12:00Z", last_signin_at: null, claims: 0, credits: 3 }, { id: 10, email: "k@example.com", created_at: "2026-12-20T09:12:00Z", last_signin_at: null, claims: 0, credits: 0 }], total: 2, per_page: 50 });
    return reply(200, { ok: true });
  };
  const ctx = await load(respond);
  await ctx.els["#tab-sales"].handlers.click();
  assert.equal(ctx.els["#panel-sales"].hidden, false);
  same(ctx.routes[1].query, { kind: "credits" });
  const sales = ctx.routes.find((r) => r.p === "/admin/placements");
  same(sales.query, { kind: "credits" });
  const summary = ctx.els["#sales-summary"].textContent;
  assert.ok(summary.includes("£396") && summary.includes("4 sales") && summary.includes("61 live") && summary.includes("9 featured") && summary.includes("- responses"), summary);
  const plan = ctx.els["#cplans-rows"].children[0];
  assert.deepEqual(plan.children.slice(0, 6).map((c) => textOf(c).trim()), ["Five entries", "£99", "5", "30", "0", "4"]);
  const sale = ctx.els["#sales-rows"].children[0];
  assert.deepEqual(sale.children.map((c) => textOf(c).trim()).slice(1), ["Five entries", "£99", "Paid", "2 of 5 used"]);
  assert.ok(textOf(ctx.els["#sales-csv"]).includes("/admin/placements.csv?kind=credits") || find(ctx.els["#sales-csv"], (n) => n.value).some((n) => n.value.endsWith("/admin/placements.csv?kind=credits")));

  // the add form posts to the credits plan route, never a price from text it cannot read
  const form = ctx.els["#cplans-form"].children[0];
  form.fields.save.handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").length, 0, "no title, no post");
  form.fields.title.value = "Ten entries";
  form.fields.price.value = "150.00";
  form.fields.currency.value = "gbp";
  form.fields.credits.value = "10";
  await form.fields.save.handlers.click();
  const post = ctx.routes.filter((r) => r.method === "POST").at(-1);
  assert.equal(post.p, "/admin/plans");
  same(post.query, { kind: "credits" });
  same(post.body, { plan: { id: 0, title: "Ten entries", price_minor: 15000, currency: "GBP", credits: 10, days: 30, featured_days: 0, sort: 0, active: true } });

  // an empty list
  const empty = await load((m, p) => (p === "/admin/inventory" ? reply(200, { ...PAGE, role: "owner" }) : reply(200, { plans: [], revenue: [], rows: [], total: 0, per_page: 50 })));
  await empty.els["#tab-sales"].handlers.click();
  assert.ok(textOf(empty.els["#sales-rows"]).includes("No sales yet."));
  assert.ok(textOf(empty.els["#cplans-rows"]).includes("No credit plans yet."));

  // contributors: remove credits asks first and only shows with credits
  await ctx.els["#tab-contributors"].handlers.click();
  const [withCredits, without] = ctx.els["#contributors-rows"].children;
  assert.equal(textOf(withCredits.children[4]).trim(), "3");
  assert.equal(find(without, (n) => n.tag === "button" && n.textContent === "Remove credits").length, 0);
  const remove = find(withCredits, (n) => n.tag === "button" && n.textContent === "Remove credits")[0];
  remove.handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST" && r.p.includes("remove_credits")).length, 0, "asks first");
  await find(withCredits, (n) => n.tag === "button" && n.textContent === "Yes")[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.method === "POST").at(-1).p, "/admin/contributors/9/remove_credits");
  assert.equal(ctx.els["#notice"].textContent, "Credits removed");
}

(async () => {
  // the sandbox has no modal dialogs, markup injection, network or storage
  for (const bad of [/\b(confirm|alert|prompt)\s*\(/, /innerHTML|insertAdjacentHTML/, /\beval\s*\(/, /hatamoto\.host/, /localStorage/, /\bfetch\s*\(/, /100vh/, /\.download\b|download=|saveAs|createObjectURL/]) {
    assert.ok(!bad.test(src), `ui/app.js must not match ${bad}`);
  }

  // the first load asks for the list with no filter
  let ctx = await load(() => reply(200, PAGE));
  assert.equal(ctx.routes.length, 1);
  assert.equal(ctx.routes[0].method, "GET");
  assert.equal(ctx.routes[0].p, "/admin/inventory");
  same(ctx.routes[0].query, {});

  // rows: name, label, price, days, then "-" for the three later-phase columns
  const rows = ctx.els["#rows"].children;
  assert.equal(rows.length, 3);
  const cells = (row) => row.children.map((c) => textOf(c).trim());
  const first = cells(rows[0]);
  assert.equal(first[0], "4 Orchard Row");
  assert.equal(first[1], "Under offer");
  assert.equal(first[3], "12");
  same(first.slice(4, 7), ["-", "-", "-"]);
  for (const r of rows) same(cells(r).slice(4, 7), ["-", "-", "-"]);

  // "(was ...)" only when a previous price is set
  assert.match(first[2], /425,000/);
  assert.match(first[2], /\(was .*440,000\)/);
  assert.ok(!/was/.test(cells(rows[1])[2]), "no previous price, no was");
  assert.equal(cells(rows[2])[2], "-");
  assert.equal(cells(rows[2])[1], "-");

  // money: whole amounts without decimals, cents with two
  assert.ok(!/\./.test(ctx.api.money(42500000, "GBP")), "whole amount has no decimals");
  assert.match(ctx.api.money(115050, "GBP"), /1,150\.50/);
  assert.equal(ctx.api.money(null, "GBP"), "-");
  assert.equal(ctx.api.label("under_offer"), "Under offer");
  assert.equal(ctx.api.label("sold_stc"), "Sold stc");
  assert.equal(ctx.api.label(""), "-");

  // footer and filter lists
  assert.match(textOf(ctx.els["#footer"]), /Showing 3 of 14/);
  assert.match(textOf(ctx.els["#footer"]), /index last reconciled/);
  assert.deepEqual(ctx.els["#status"].children.map((o) => o.value), ["for_sale", "under_offer"]);
  assert.deepEqual(ctx.els["#market"].children.map((o) => o.value), ["sale", "rent"]);

  // never reconciled
  ctx = await load(() => reply(200, { ...PAGE, last_reconciled: null }));
  assert.ok(textOf(ctx.els["#footer"]).includes(ctx.api.STRINGS.never));
  assert.match(textOf(ctx.els["#footer"]), /within a few minutes/);
  assert.ok(!/index last reconciled/.test(textOf(ctx.els["#footer"])));

  // empty index
  ctx = await load(() => reply(200, { ...PAGE, items: [], total: 0, all: 0 }));
  assert.ok(textOf(ctx.els["#rows"]).includes(ctx.api.STRINGS.empty));
  assert.match(textOf(ctx.els["#footer"]), /Showing 0 of 0/);

  // filters change the query and reset the page to 1
  ctx = await load(() => reply(200, PAGE));
  await ctx.els["#pager"].children[2].handlers.click();
  assert.equal(ctx.api.state.page, 2);
  same(ctx.routes.at(-1).query, { page: "2" });
  ctx.els["#q"].value = " Orchard ";
  await ctx.els["#q"].handlers.change();
  assert.equal(ctx.api.state.page, 1);
  same(ctx.routes.at(-1).query, { q: "Orchard" });
  ctx.els["#status"].value = "for_sale";
  await ctx.els["#status"].handlers.change();
  same(ctx.routes.at(-1).query, { q: "Orchard", status: "for_sale" });
  ctx.els["#market"].value = "rent";
  await ctx.els["#market"].handlers.change();
  same(ctx.routes.at(-1).query, { q: "Orchard", status: "for_sale", market: "rent" });

  // Export CSV shows the address and the hint; it never downloads
  ctx.els["#export"].handlers.click();
  const csv = ctx.els["#csv"];
  assert.equal(csv.hidden, false);
  const addr = find(csv, (n) => n.tag === "input")[0];
  assert.equal(addr.readOnly, true);
  assert.equal(addr.value, "/api/v1/p/listings/admin/inventory.csv?q=Orchard&status=for_sale&market=rent");
  assert.ok(textOf(csv).includes(ctx.api.STRINGS.csvHint));
  addr.handlers.click();
  assert.equal(addr.selected, true);
  ctx.els["#q"].value = "";
  await ctx.els["#q"].handlers.change();
  assert.equal(csv.hidden, true, "a filter change hides the old address");
  assert.equal(ctx.api.csvPath(), "/api/v1/p/listings/admin/inventory.csv?status=for_sale&market=rent");

  // Edit shows the entry id to copy
  ctx = await load(() => reply(200, PAGE));
  const editCell = ctx.els["#rows"].children[1].children[7];
  find(editCell, (n) => n.tag === "button")[0].handlers.click();
  assert.ok(ctx.els["#notice"].textContent.includes("e2"));
  assert.equal(find(editCell, (n) => n.tag === "input")[0].value, "e2");

  // an error reply shows the notice and does not throw
  ctx = await load(() => reply(503, { ok: false, error: "unavailable" }));
  assert.equal(ctx.els["#notice"].textContent, "unavailable");
  assert.equal(ctx.els["#notice"].hidden, false);
  assert.ok(ctx.els["#notice"].classes.has("error"));

  await enquiriesTab();
  await mapTab();
  await alertsTab();
  await claimsTab();
  await suggestTabs();
  await placementTabs();
  await salesTab();
  await reviewsAndReportsTabs();

  console.log("ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
