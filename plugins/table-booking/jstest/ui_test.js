// Run with: node jstest/ui_test.js
// Runs ui/app.js against a minimal DOM stub; no dependencies. Lives outside
// ui/ because everything under ui/ is served.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const src = fs.readFileSync(path.join(__dirname, "..", "ui", "app.js"), "utf8");
const html = fs.readFileSync(path.join(__dirname, "..", "ui", "index.html"), "utf8");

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
    this.classList = { toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)), add: (c) => this.classes.add(c), remove: (c) => this.classes.delete(c) };
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
}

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

const STATUS = {
  ok: true, role: "owner", counts: {}, walkin_default_pct: 10, currency: "EUR", currency_exp: 2,
  payments: { rules: 0, experiences: 0, keys_ready: false, test_mode: false },
};
const LISTS = {
  services: [{ id: 1, name: "Dinner", weekdays: [5, 6], first_seating: "18:00", last_seating: "21:00", turn_1_2: 90, turn_3_4: 90, turn_5_6: 120, turn_7_plus: 120, pacing_covers: 8, mode: "tables", covers_cap: null, walkin_pct: 0, confirm_text: "" }],
  areas: [{ id: 1, name: "Inside", code: "inside", online: true }],
  tables: [
    { id: 2, label: "T2", area_id: 1, min_seats: 2, max_seats: 4, online: true },
    { id: 3, label: "T3", area_id: 1, min_seats: 2, max_seats: 4, online: true },
  ],
  combos: [],
  closures: [],
  rules: [{ id: 7, name: "Weekend deposit", priority: 10, party_min: 4, party_max: null, service_id: 1, weekdays: [5, 6], first_day: null, last_day: "2027-12-31", kind: "deposit", per_guest_cents: 1500, cancel_hours: null, online: true }],
  experiences: [],
};

const PNG = "data:image/png;base64,iVBORw0KGgo=";
const MENUS = {
  ok: true, menu_url: "https://example.com/menu", qr: PNG, no_address: false,
  menus: [
    { slug: "lunch", name: "Lunch", url: "https://example.com/menu#lunch", qr: PNG },
    { slug: "dinner", name: "Dinner", url: "https://example.com/menu#dinner", qr: PNG },
  ],
};

// standard answers the setup routes from LISTS and the menus route from MENUS.
function standard(method, p) {
  if (method === "GET" && p === "/admin/menus") return reply(200, MENUS);
  const m = /^\/admin\/setup\/(\w+)$/.exec(p);
  if (method === "GET" && m) return reply(200, { ok: true, rows: LISTS[m[1]] });
  return reply(200, { ok: true, id: 1 });
}

async function load({ respond = standard, status = () => reply(200, STATUS) } = {}) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const timers = [];
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body) => {
      routes.push({ method, p, body });
      return p === "/admin/status" ? status() : respond(method, p, body);
    },
  };
  const mod = { exports: {} };
  let clock = 1000000;
  class FakeDate extends Date { static now() { return clock; } }
  const context = vm.createContext({ document, hatamoto, module: mod, setTimeout: (fn) => timers.push(fn), Date: FakeDate });
  vm.runInContext(src, context);
  await mod.exports.started;
  return { els, routes, api: mod.exports, tick: (ms) => { clock += ms; }, panel: els["#panel-setup"], notice: els["#notice"] };
}

// cards returns the cards of a kind: saved rows first, the Add card last.
function cards(ctx, kind) {
  const sec = find(ctx.panel, (n) => n.id === `kind-${kind}`)[0];
  return find(sec, (n) => /\brec\b/.test(n.className));
}
const input = (rec, name) => find(rec, (n) => n.name === name)[0];
const btn = (rec, text) => find(rec, (n) => n.tag === "button" && n.textContent === text)[0];
const posts = (ctx) => ctx.routes.filter((r) => r.method === "POST");

(async () => {
  // 1. the sandbox has no modal dialogs, markup injection, network or storage
  for (const bad of [/\b(confirm|alert|prompt)\s*\(/, /innerHTML|insertAdjacentHTML/, /\beval\s*\(/, /hatamoto\.host/, /localStorage/, /\bfetch\s*\(/, /100vh/]) {
    assert.ok(!bad.test(src), `ui/app.js must not match ${bad}`);
  }
  assert.ok(!/<script(?![^>]*\ssrc=)[^>]*>/i.test(html), "no inline script");
  assert.ok(!/<script[^>]*>\s*\S[^<]*<\/script>/i.test(html), "no script body");
  assert.ok(!/\sstyle\s*=/i.test(html), "no style attribute");
  assert.ok(!/\son[a-z]+\s*=/i.test(html), "no on* attribute");

  // 2. three tabs: Setup, Bookings and Menus
  assert.ok(html.includes('id="tab-setup"'));
  assert.ok(html.includes('id="tab-bookings"') && html.includes('id="panel-bookings"'));
  assert.ok(html.includes('id="tab-menus"') && html.includes('id="panel-menus"'));
  for (const t of ["private"]) assert.ok(!html.includes(`id="tab-${t}`), `no ${t} tab`);
  assert.ok(html.includes('id="tab-today"') && html.includes('id="panel-today"'));
  assert.ok(html.includes('id="tab-guests"') && html.includes('id="panel-guests"'));
  const order = ["tab-today", "tab-setup", "tab-bookings", "tab-guests", "tab-menus", "tab-enquiries", "tab-giftcards"].map((id) => html.indexOf(`id="${id}"`));
  assert.ok(order.every((n, i) => n > 0 && (i === 0 || n > order[i - 1])), "tab order: Today, Setup, Bookings, Guests, Menus, Private dining, Gift cards");
  // nothing remote: no absolute address in the served files
  const css = fs.readFileSync(path.join(__dirname, "..", "ui", "app.css"), "utf8");
  for (const [name, text] of [["index.html", html], ["app.js", src], ["app.css", css]]) {
    assert.ok(!/https?:\/\//i.test(text), `ui/${name} must not hold a remote address`);
  }
  for (const bad of [/window\.print|\bprint\s*\(/, /\bstyle\s*=/]) assert.ok(!bad.test(src), `ui/app.js must not match ${bad}`);

  // 3. boot
  let ctx = await load();
  same(ctx.routes.map((r) => `${r.method} ${r.p}`), [
    "GET /admin/status", "GET /admin/setup/services", "GET /admin/setup/areas", "GET /admin/setup/tables", "GET /admin/setup/combos", "GET /admin/setup/closures",
    "GET /admin/setup/rules", "GET /admin/setup/experiences",
  ]);
  const heads = find(ctx.panel, (n) => n.tag === "h2").map((n) => n.textContent);
  same(heads, ["Services", "Areas", "Tables", "Combinations", "Closed dates", "Payment rules", "Experiences"]);

  // 4. a refused status asks for the Database permission and loads nothing
  ctx = await load({ status: () => reply(503, { error: "unavailable" }) });
  assert.equal(ctx.notice.textContent, ctx.api.STRINGS.grantDb);
  assert.ok(ctx.notice.classes.has("error"));
  assert.ok(!ctx.routes.some((r) => r.p.startsWith("/admin/setup")));

  // 5. saving a new area posts the row without an id, then reloads
  ctx = await load();
  let add = cards(ctx, "areas").at(-1);
  input(add, "name").value = "Inside";
  input(add, "code").value = "inside";
  const before = ctx.routes.length;
  await btn(add, "Add").handlers.click();
  same(posts(ctx).map((r) => [r.p, r.body]), [["/admin/setup/areas", { name: "Inside", code: "inside", online: true }]]);
  assert.ok(ctx.routes.slice(before).some((r) => r.method === "GET" && r.p === "/admin/setup/areas"), "areas reloaded");
  assert.equal(ctx.notice.textContent, "Saved.");

  // 6. delete needs two clicks
  ctx = await load();
  let del = btn(cards(ctx, "tables")[0], "Delete");
  await del.handlers.click();
  assert.equal(posts(ctx).length, 0, "one click posts nothing");
  assert.equal(del.textContent, "Confirm delete");
  ctx.tick(1000);
  await del.handlers.click();
  same(posts(ctx).map((r) => [r.p, r.body]), [["/admin/setup/tables/2/delete", null]]);

  // 7. mode tables sends a null cap and disables the field; covers sends the number
  ctx = await load();
  add = cards(ctx, "services").at(-1);
  const mode = input(add, "mode");
  const cap = input(add, "covers_cap");
  assert.equal(cap.disabled, true);
  input(add, "name").value = "Lunch";
  input(add, "day-2").checked = true;
  await btn(add, "Add").handlers.click();
  assert.equal(posts(ctx)[0].body.covers_cap, null);
  assert.equal(posts(ctx)[0].body.mode, "tables");
  assert.equal(posts(ctx)[0].body.confirm_text, "", "the guest tick text is sent, empty by default");
  ctx = await load();
  add = cards(ctx, "services").at(-1);
  input(add, "confirm_text").value = "I accept the tasting terms";
  input(add, "name").value = "Tasting";
  input(add, "day-2").checked = true;
  await btn(add, "Add").handlers.click();
  assert.equal(posts(ctx)[0].body.confirm_text, "I accept the tasting terms");
  ctx = await load();
  add = cards(ctx, "services").at(-1);
  input(add, "mode").value = "covers";
  input(add, "mode").handlers.change();
  assert.equal(input(add, "covers_cap").disabled, false);
  input(add, "covers_cap").value = "40";
  input(add, "name").value = "Brunch";
  input(add, "day-7").checked = true;
  await btn(add, "Add").handlers.click();
  assert.equal(posts(ctx)[0].body.covers_cap, 40);
  assert.equal(posts(ctx)[0].body.mode, "covers");

  // 8. weekdays and combination tables are read from the ticks
  ctx = await load();
  add = cards(ctx, "services").at(-1);
  input(add, "name").value = "Lunch";
  input(add, "day-2").checked = true;
  input(add, "day-3").checked = true;
  await btn(add, "Add").handlers.click();
  same(posts(ctx)[0].body.weekdays, [2, 3]);
  ctx = await load();
  add = cards(ctx, "combos").at(-1);
  input(add, "table-2").checked = true;
  input(add, "table-3").checked = true;
  input(add, "min_seats").value = "4";
  input(add, "max_seats").value = "8";
  await btn(add, "Add").handlers.click();
  same(posts(ctx)[0].body, { table_ids: [2, 3], min_seats: 4, max_seats: 8 });
  // no day ticked: nothing is sent
  ctx = await load();
  add = cards(ctx, "services").at(-1);
  await btn(add, "Add").handlers.click();
  assert.equal(posts(ctx).length, 0);
  assert.equal(ctx.notice.textContent, ctx.api.STRINGS.pickDays);

  // 9. the plugin's error text reaches the notice
  ctx = await load({
    respond: (m, p) => (m === "POST" ? reply(409, { ok: false, error: "that area code is already used" }) : standard(m, p)),
  });
  add = cards(ctx, "areas").at(-1);
  input(add, "name").value = "Bar";
  input(add, "code").value = "inside";
  await btn(add, "Add").handlers.click();
  assert.equal(ctx.notice.textContent, "that area code is already used");
  assert.ok(ctx.notice.classes.has("error"));

  // 10. a new service leaves the walk-in share empty (the setting applies) and sends null
  ctx = await load();
  add = cards(ctx, "services").at(-1);
  assert.equal(input(add, "walkin_pct").value, "");
  assert.equal(input(add, "walkin_pct").placeholder, "default");
  input(add, "name").value = "Brunch";
  input(add, "day-6").checked = true;
  await btn(add, "Add").handlers.click();
  assert.equal(posts(ctx)[0].body.walkin_pct, null);
  assert.equal(input(add, "first_seating").value, "12:00");

  // 11. a bridge refusal without a status (expired session) is an error: no
  // "Saved." and the lists are not redrawn empty
  ctx = await load({ respond: (m, p) => (m === "POST" ? { error: "too many requests" } : standard(m, p)) });
  add = cards(ctx, "areas").at(-1);
  input(add, "name").value = "Bar";
  input(add, "code").value = "bar";
  await btn(add, "Add").handlers.click();
  assert.equal(ctx.notice.textContent, "too many requests");
  assert.ok(ctx.notice.classes.has("error"));
  assert.equal(cards(ctx, "services").length, LISTS.services.length + 1);
  ctx = await load({ respond: (m, p) => (m === "POST" ? { status: 0 } : standard(m, p)) });
  add = cards(ctx, "areas").at(-1);
  input(add, "name").value = "Bar";
  input(add, "code").value = "bar";
  await btn(add, "Add").handlers.click();
  assert.ok(ctx.notice.classes.has("error"));
  assert.notEqual(ctx.notice.textContent, ctx.api.STRINGS.saved);

  // 12. a cut list shows a notice, a complete one does not
  ctx = await load({ respond: (m, p) => (m === "GET" && p.endsWith("/closures") ? reply(200, { ok: true, rows: [], truncated: true }) : standard(m, p)) });
  const notices = (kind) => find(find(ctx.panel, (n) => n.id === `kind-${kind}`)[0], (n) => n.textContent === ctx.api.STRINGS.truncated).length;
  assert.equal(notices("closures"), 1);
  assert.equal(notices("areas"), 0);

  // 13. the Menus tab: one card for all menus, one per menu, only data: images
  const openMenus = async (c) => { await c.els["#tab-menus"].handlers.click(); return c.els["#panel-menus"]; };
  ctx = await load();
  let menus = await openMenus(ctx);
  assert.equal(menus.hidden, false);
  assert.equal(ctx.els["#panel-setup"].hidden, true);
  assert.ok(ctx.els["#tab-menus"].classes.has("active"));
  assert.ok(ctx.routes.some((r) => r.method === "GET" && r.p === "/admin/menus"));
  let mc = find(menus, (n) => n.className === "menu-card");
  const titles = mc.map((c) => find(c, (n) => n.tag === "h3")[0].textContent);
  same(titles, ["All menus", "Table poster", "Lunch", "Dinner"]);
  const imgs = find(menus, (n) => n.tag === "img");
  assert.equal(imgs.length, 3);
  for (const i of imgs) assert.ok(i.src.startsWith("data:image/png;base64,"), "image source is a data URI");
  assert.equal(imgs[1].alt, "QR code for Lunch");
  assert.ok(textOf(menus).includes("https://example.com/menu#lunch"));
  assert.equal(ctx.notice.hidden, true);

  // 14. poster mode shows one card, Back leaves it, a table label is only a caption
  const body = ctx.els.body;
  await btn(mc[2], "Show poster").handlers.click();
  assert.ok(body.classes.has("poster"));
  assert.ok(mc[2].classes.has("selected"));
  assert.equal(ctx.els["#poster-bar"].hidden, false);
  assert.ok(textOf(menus).includes("Print with your browser (Ctrl+P or Cmd+P)"));
  await btn(menus, "Back").handlers.click();
  assert.ok(!body.classes.has("poster"));
  assert.ok(!mc[2].classes.has("selected"));
  const pick = find(mc[1], (n) => n.tag === "select")[0];
  same(find(pick, (n) => n.tag === "option").map((o) => o.textContent), ["T2", "T3"]);
  pick.value = "T2";
  await btn(mc[1], "Show poster").handlers.click();
  assert.ok(mc[0].classes.has("selected"), "the All-menus card is the poster");
  assert.equal(mc[0].caption.textContent, "Table T2");
  assert.equal(mc[0].caption.hidden, false);
  assert.equal(find(mc[0], (n) => n.tag === "img")[0].src, PNG);
  await btn(menus, "Back").handlers.click();
  assert.equal(mc[0].caption.textContent, "");
  assert.equal(mc[0].caption.hidden, true);

  // 15. a qr that is not a PNG data URI renders no image
  ctx = await load({
    respond: (m, p) => (p === "/admin/menus" ? reply(200, { ...MENUS, qr: "https://example.com/x.png", menus: [{ slug: "a", name: "A", url: "u", qr: "javascript:alert(1)" }] }) : standard(m, p)),
  });
  menus = await openMenus(ctx);
  assert.equal(find(menus, (n) => n.tag === "img").length, 0);
  assert.equal(find(menus, (n) => n.tag === "button" && n.textContent === "Show poster").length, 0);
  assert.ok(textOf(menus).includes("A"));

  // 16. no site address: the notice says so and the names still list
  ctx = await load({ respond: (m, p) => (p === "/admin/menus" ? reply(200, { ok: true, menu_url: "", qr: "", no_address: true, menus: [{ slug: "a", name: "Aperitivo", url: "", qr: "" }] }) : standard(m, p)) });
  menus = await openMenus(ctx);
  assert.equal(ctx.notice.textContent, ctx.api.STRINGS.noAddress);
  assert.ok(textOf(menus).includes("Aperitivo"));

  // 17. a refused menus route asks for Entities read; no menus is said plainly
  ctx = await load({ respond: (m, p) => (p === "/admin/menus" ? reply(503, { error: "unavailable" }) : standard(m, p)) });
  await openMenus(ctx);
  assert.equal(ctx.notice.textContent, ctx.api.STRINGS.grantEntities);
  assert.ok(ctx.notice.classes.has("error"));
  ctx = await load({ respond: (m, p) => (p === "/admin/menus" ? reply(200, { ok: true, menu_url: "", qr: "", no_address: false, menus: [] }) : standard(m, p)) });
  menus = await openMenus(ctx);
  assert.ok(textOf(menus).includes("No published menus yet."));

  // 18. without the database the Menus tab still works and Setup says why
  ctx = await load({ status: () => reply(503, { error: "unavailable" }), respond: (m, p) => (p.startsWith("/admin/setup") ? reply(503, { error: "unavailable" }) : standard(m, p)) });
  assert.ok(textOf(ctx.panel).includes(ctx.api.STRINGS.grantDb));
  menus = await openMenus(ctx);
  assert.equal(find(menus, (n) => n.className === "menu-card").length, 3, "no table poster without table labels");
  assert.equal(ctx.notice.hidden, true);
  await ctx.els["#tab-setup"].handlers.click();
  assert.equal(ctx.els["#panel-menus"].hidden, true);
  assert.ok(ctx.els["#tab-setup"].classes.has("active"));

  // 19. the rules form: "15.00" becomes 1500 with exp 2, "1500" stays 1500 with exp 0, no float
  ctx = await load();
  let rec = cards(ctx, "rules")[0];
  assert.equal(input(rec, "per_guest_cents").value, "15.00", "cents are shown as a decimal");
  add = cards(ctx, "rules").at(-1);
  input(add, "name").value = "Big tables";
  input(add, "per_guest_cents").value = "15.00";
  input(add, "party_min").value = "6";
  input(add, "priority").value = "5";
  input(add, "kind").value = "guarantee";
  await btn(add, "Add").handlers.click();
  same(posts(ctx)[0], {
    method: "POST", p: "/admin/setup/rules",
    body: { name: "Big tables", priority: 5, party_min: 6, party_max: null, service_id: null, weekdays: [], first_day: null, last_day: null, kind: "guarantee", per_guest_cents: 1500, cancel_hours: null, online: true },
  });
  for (const [exp, text, want] of [[2, "15", 1500], [2, "15.5", 1550], [2, "0.05", 5], [0, "1500", 1500], [3, "1.5", 1500], [2, "19999999.99", 1999999999]]) {
    ctx = await load({ status: () => reply(200, { ...STATUS, currency_exp: exp }) });
    add = cards(ctx, "rules").at(-1);
    input(add, "name").value = "R";
    input(add, "per_guest_cents").value = text;
    await btn(add, "Add").handlers.click();
    assert.equal(posts(ctx)[0].body.per_guest_cents, want, `${text} with exp ${exp}`);
  }
  for (const [exp, text] of [[2, "15.555"], [0, "15.5"], [2, "abc"], [2, ""], [2, "-1"], [2, "1e3"]]) {
    ctx = await load({ status: () => reply(200, { ...STATUS, currency_exp: exp }) });
    add = cards(ctx, "rules").at(-1);
    input(add, "name").value = "R";
    input(add, "per_guest_cents").value = text;
    await btn(add, "Add").handlers.click();
    assert.equal(posts(ctx).length, 0, `${text} with exp ${exp} posts nothing`);
    assert.equal(ctx.notice.textContent, ctx.api.STRINGS.badAmount);
  }
  assert.equal(ctx.api.centsText(5, 2), "0.05");
  assert.equal(ctx.api.centsText(1500, 0), "1500");
  assert.equal(ctx.api.centsText(1500, 3), "1.500");

  // 20. an editor sees the rules read-only: no Save, no Delete, no Add, inputs disabled
  ctx = await load({ status: () => reply(200, { ...STATUS, role: "editor" }) });
  rec = cards(ctx, "rules")[0];
  assert.equal(cards(ctx, "rules").length, 1, "no Add card for an editor");
  assert.equal(find(rec, (n) => n.tag === "button").length, 0);
  assert.equal(input(rec, "name").disabled, true);
  assert.equal(input(rec, "day-5").disabled, true);
  assert.ok(textOf(find(ctx.panel, (n) => n.id === "kind-rules")[0]).includes(ctx.api.STRINGS.ownerOnly));
  assert.ok(btn(cards(ctx, "areas")[0], "Save"), "other kinds stay editable");
  assert.equal(find(cards(ctx, "experiences").at(-1), (n) => n.tag === "button").length, 1, "experiences keep Add for an editor");

  // 21. experiences: times become an array, area is optional
  ctx = await load();
  add = cards(ctx, "experiences").at(-1);
  input(add, "code").value = "tasting";
  input(add, "name").value = "Tasting";
  input(add, "day-6").checked = true;
  input(add, "times").value = "19:30, 18:00";
  await btn(add, "Add").handlers.click();
  same(posts(ctx)[0].body, { code: "tasting", name: "Tasting", service_id: 1, area_id: null, weekdays: [6], times: ["19:30", "18:00"], online: true });
  for (const bad of ["", "25:00", "18:00;19:00", "7:30"]) {
    ctx = await load();
    add = cards(ctx, "experiences").at(-1);
    input(add, "day-6").checked = true;
    input(add, "times").value = bad;
    await btn(add, "Add").handlers.click();
    assert.equal(posts(ctx).length, 0, `times ${JSON.stringify(bad)} post nothing`);
    assert.equal(ctx.notice.textContent, ctx.api.STRINGS.badTimes);
  }
  assert.ok(textOf(find(ctx.panel, (n) => n.id === "kind-experiences")[0]).includes("come from the experience page with the same code"));

  // 22. the payments warning: shown when payments are set up and the keys are missing, with the test badge
  const withPayments = (payments) => load({ status: () => reply(200, { ...STATUS, payments }) });
  const warns = (c) => find(c.panel, (n) => n.textContent === c.api.STRINGS.payNoKeys).length;
  const badges = (c) => find(c.panel, (n) => n.textContent === "Test mode").length;
  ctx = await withPayments({ rules: 1, experiences: 0, keys_ready: false, test_mode: false });
  assert.equal(warns(ctx), 1);
  assert.equal(badges(ctx), 0);
  ctx = await withPayments({ rules: 0, experiences: 2, keys_ready: false, test_mode: false });
  assert.equal(warns(ctx), 1);
  ctx = await withPayments({ rules: 1, experiences: 1, keys_ready: true, test_mode: true });
  assert.equal(warns(ctx), 0);
  assert.equal(badges(ctx), 1);
  ctx = await withPayments({ rules: 0, experiences: 0, keys_ready: false, test_mode: false });
  assert.equal(warns(ctx), 0, "no payments set up: no warning");
  ctx = await load({ status: () => reply(200, { ok: true, role: "owner", counts: {} }) });
  assert.equal(warns(ctx), 0, "an older status answer shows no warning");

  // 23. the Bookings tab: the money row, the desk buttons and who sees them
  const EUR = "\u20ac";
  const DAY = {
    ok: true, date: "2027-01-15", currency: "EUR", currency_exp: 2, truncated: false,
    rows: [
      { id: 11, time: "19:00", starts: 500, name: "Mendes", party: 2, tables: ["T6"], status: "no_show", pay_kind: "guarantee", currency: "EUR", noshow_fee_cents: 4000,
        paid_cents: 0, refunded_cents: 0, chargeable: true, refundable: false, money: [{ kind: "guarantee", status: "saved", amount: 0, refunded: 0 }] },
      { id: 12, time: "19:30", starts: 500, name: "Costa", party: 4, tables: ["T2", "T3"], status: "confirmed", pay_kind: "deposit", currency: "EUR", noshow_fee_cents: 0,
        paid_cents: 6000, refunded_cents: 0, chargeable: false, refundable: true, money: [{ kind: "deposit", status: "paid", amount: 6000, refunded: 0 }] },
      { id: 13, time: "20:00", starts: 5000000, name: "Dias", party: 2, tables: [], status: "confirmed", pay_kind: "prepaid", currency: "EUR", noshow_fee_cents: 0,
        paid_cents: 17000, refunded_cents: 6000, chargeable: false, refundable: false, money: [{ kind: "prepaid", status: "refund_due", amount: 17000, refunded: 6000 }, { kind: "prepaid", status: "paid", amount: 17000, refunded: 0 }] },
    ],
  };
  let charged = { status: "charged" };
  const dayAnswer = (m, p, body) => {
    if (m === "GET" && p.startsWith("/admin/bookings")) return reply(200, DAY);
    if (m === "POST" && /^\/admin\/bookings\/\d+\/(no-show|refund)$/.test(p)) return reply(200, charged);
    return standard(m, p, body);
  };
  const openDay = async (role) => {
    const c = await load({ respond: dayAnswer, status: () => reply(200, { ...STATUS, role }) });
    await c.els["#tab-bookings"].handlers.click();
    return c;
  };
  const dayButtons = (c) => find(c.els["#panel-bookings"], (n) => n.tag === "button").map((n) => n.textContent);
  ctx = await openDay("editor");
  assert.equal(ctx.els["#panel-bookings"].hidden, false);
  assert.equal(ctx.els["#panel-setup"].hidden, true);
  assert.ok(ctx.routes.some((r) => r.method === "GET" && r.p === "/admin/bookings"), "today is the server's default");
  let dayText = textOf(ctx.els["#panel-bookings"]);
  assert.ok(dayText.includes("19:00 Mendes 2 T6 (no-show)"), dayText);
  assert.ok(dayText.includes(`Card saved, ${EUR}40 no-show fee`), "4000 with exp 2 shows as 40");
  assert.ok(dayText.includes(`Deposit ${EUR}60 paid: take off the bill`));
  assert.ok(dayText.includes(`Refunded ${EUR}60`) && dayText.includes(`Paid ${EUR}170`));
  assert.ok(dayText.includes("19:30 Costa 4 T2+T3"));
  same(dayButtons(ctx), ["Charge " + EUR + "40?", "No-show"], "an editor sees Charge and No-show, never Refund; No-show only after the start");
  ctx = await openDay("owner");
  same(dayButtons(ctx), ["Charge " + EUR + "40?", "No-show", "Refund"]);
  assert.equal(find(ctx.els["#panel-bookings"], (n) => n.type === "date")[0].value, "2027-01-15");
  // a charge needs the second click, posts {charge:true} and shows the outcome
  let chargeBtn = find(ctx.els["#panel-bookings"], (n) => n.tag === "button" && n.textContent === "Charge " + EUR + "40?")[0];
  await chargeBtn.handlers.click();
  assert.equal(posts(ctx).length, 0, "the first click only arms");
  assert.equal(chargeBtn.textContent, "Charge now");
  ctx.tick(1000);
  charged = { status: "link_sent" };
  await chargeBtn.handlers.click();
  same(posts(ctx).map((r) => [r.p, r.body]), [["/admin/bookings/11/no-show", { charge: true }]]);
  assert.equal(ctx.notice.textContent, ctx.api.STRINGS.outcome.link_sent);
  assert.ok(ctx.notice.textContent.includes("emailed a payment link"));
  // no-show posts {charge:false}; refund posts {} and says refunded
  let target = find(ctx.els["#panel-bookings"], (n) => n.tag === "button" && n.textContent === "No-show")[0];
  await target.handlers.click();
  ctx.tick(1000);
  await target.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/bookings/12/no-show", body: { charge: false } });
  target = find(ctx.els["#panel-bookings"], (n) => n.tag === "button" && n.textContent === "Refund")[0];
  await target.handlers.click();
  ctx.tick(1000);
  charged = { status: "refunded" };
  await target.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/bookings/12/refund", body: {} });
  assert.equal(ctx.notice.textContent, "Refunded.");
  // a refused action shows its error and re-enables the buttons
  charged = { status: "declined" };
  ctx = await openDay("owner");
  chargeBtn = find(ctx.els["#panel-bookings"], (n) => n.tag === "button" && n.textContent === "Charge " + EUR + "40?")[0];
  await chargeBtn.handlers.click();
  ctx.tick(1000);
  await chargeBtn.handlers.click();
  assert.equal(ctx.notice.textContent, "The card was declined.");
  // changing the day asks for that day; an empty day and a refused list say so
  const dayInput = find(ctx.els["#panel-bookings"], (n) => n.type === "date")[0];
  dayInput.value = "2027-02-01";
  await dayInput.handlers.change();
  assert.equal(ctx.routes.at(-1).p, "/admin/bookings?date=2027-02-01");
  ctx = await load({ respond: (m, p) => (p.startsWith("/admin/bookings") && m === "GET" ? reply(200, { ...DAY, rows: [] }) : standard(m, p)) });
  await ctx.els["#tab-bookings"].handlers.click();
  assert.ok(textOf(ctx.els["#panel-bookings"]).includes("No bookings this day."));
  ctx = await load({ respond: (m, p) => (p.startsWith("/admin/bookings") && m === "GET" ? reply(503, { error: "unavailable" }) : standard(m, p)) });
  await ctx.els["#tab-bookings"].handlers.click();
  assert.equal(ctx.notice.textContent, ctx.api.STRINGS.grantDb);
  assert.equal(ctx.api.STRINGS.outcome.not_configured, "The Stripe keys are missing.");

  console.log("ui_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
