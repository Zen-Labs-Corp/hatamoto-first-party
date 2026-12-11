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

const STATUS = { ok: true, role: "owner", counts: {}, walkin_default_pct: 10 };
const LISTS = {
  services: [{ id: 1, name: "Dinner", weekdays: [5, 6], first_seating: "18:00", last_seating: "21:00", turn_1_2: 90, turn_3_4: 90, turn_5_6: 120, turn_7_plus: 120, pacing_covers: 8, mode: "tables", covers_cap: null, walkin_pct: 0 }],
  areas: [{ id: 1, name: "Inside", code: "inside", online: true }],
  tables: [
    { id: 2, label: "T2", area_id: 1, min_seats: 2, max_seats: 4, online: true },
    { id: 3, label: "T3", area_id: 1, min_seats: 2, max_seats: 4, online: true },
  ],
  combos: [],
  closures: [],
};

// standard answers the setup routes from LISTS.
function standard(method, p) {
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

  // 2. one tab only
  assert.ok(html.includes('id="tab-setup"'));
  for (const t of ["today", "bookings", "private", "gift", "menus"]) assert.ok(!html.includes(`id="tab-${t}`), `no ${t} tab`);

  // 3. boot
  let ctx = await load();
  same(ctx.routes.map((r) => `${r.method} ${r.p}`), [
    "GET /admin/status", "GET /admin/setup/services", "GET /admin/setup/areas", "GET /admin/setup/tables", "GET /admin/setup/combos", "GET /admin/setup/closures",
  ]);
  const heads = find(ctx.panel, (n) => n.tag === "h2").map((n) => n.textContent);
  same(heads, ["Services", "Areas", "Tables", "Combinations", "Closed dates"]);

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

  console.log("ui_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
