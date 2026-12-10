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
  return { els, routes, api: mod.exports };
}

const same = (got, want, msg) => assert.deepEqual(JSON.parse(JSON.stringify(got)), want, msg);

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

  console.log("ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
