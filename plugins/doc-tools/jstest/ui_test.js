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
    this.hidden = false;
    this.textContent = "";
    this.className = "";
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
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

// load runs the page; respond() returns the {status, body} of the data route.
async function load(respond) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p) => { routes.push(method + " " + p); return respond(); },
  };
  const mod = { exports: {} };
  const context = vm.createContext({ document, hatamoto, module: mod });
  vm.runInContext(src, context);
  await mod.exports.started;
  return { els, routes, api: mod.exports };
}

const XSS = "<img src=x onerror=alert(1)>";
const SAMPLE = {
  since: "2027-02-10T00:00:00Z", votes: 1284, yes_percent: 86, comments: 57, pages_under_60: 4, retention_days: 180,
  pages: [
    { path: "/docs/backup", title: "Back up and restore", yes: 22, no: 19, latest_comment: XSS },
    { path: "/docs/https", title: "Add HTTPS", yes: 31, no: 13, latest_comment: null },
  ],
};

(async () => {
  // no markup injection, network or storage
  for (const bad of [/innerHTML|outerHTML|insertAdjacentHTML/, /document\.write/, /\beval\s*\(/, /\bfetch\s*\(/, /localStorage/, /\.style\b/]) {
    assert.ok(!bad.test(src), `ui/app.js must not match ${bad}`);
  }

  let ctx = await load(async () => reply(200, SAMPLE));
  assert.deepEqual(ctx.routes, ["GET /admin/feedback"]);
  assert.equal(ctx.els["#note"].textContent, "Kept 180 days. No name, no IP address.");
  const tiles = ctx.els["#kpis"].children.map(textOf).map((s) => s.replace(/\s+/g, " ").trim());
  assert.deepEqual(tiles, ["1,284 votes", "86% said yes", "57 comments", "4 pages under 60%"]);
  assert.equal(ctx.els["#table"].hidden, false);
  assert.equal(ctx.els["#empty"].hidden, true);
  const rows = ctx.els["#rows"].children;
  assert.equal(rows.length, 2);

  // the comment is text, never markup
  const quotes = find(ctx.els["#rows"], (n) => n.className === "quote");
  assert.equal(quotes.length, 1);
  assert.equal(quotes[0].textContent, '"' + XSS + '"');
  assert.equal(find(ctx.els["#rows"], (n) => n.tag === "img").length, 0, "no img element may be created");
  assert.ok(textOf(rows[0]).includes("Back up and restore"));

  // an empty period shows the empty state
  ctx = await load(async () => reply(200, { votes: 0, yes_percent: 0, comments: 0, pages_under_60: 0, retention_days: 30, pages: [] }));
  assert.equal(ctx.els["#empty"].hidden, false);
  assert.equal(ctx.els["#table"].hidden, true);
  assert.equal(ctx.els["#note"].textContent, "Kept 30 days. No name, no IP address.");

  // a route error is shown as text
  ctx = await load(async () => reply(503, { error: "Feedback storage is not ready." }));
  assert.equal(ctx.els["#notice"].hidden, false);
  assert.equal(ctx.els["#notice"].textContent, "Feedback storage is not ready.");

  assert.equal(ctx.api.fmt(1284), "1,284");
  assert.equal(ctx.api.fmt(7), "7");
  console.log("ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
