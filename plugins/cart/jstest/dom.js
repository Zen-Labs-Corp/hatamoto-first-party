// Test harness for the shop admin page: a minimal DOM stub, a vm context that
// runs the ui files as the browser would (plain scripts sharing one global
// scope) and a fake hatamoto.route. No dependencies. Lives outside ui/
// because everything under ui/ is served.
"use strict";
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const UI = path.join(__dirname, "..", "ui");

class Node {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.handlers = {};
    this.hidden = false;
    this.value = "";
    this.textContent = "";
    this.className = "";
    this.checked = false;
    this.disabled = false;
    this.style = {};
    this.classes = new Set();
    this.classList = {
      toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)),
      add: (c) => this.classes.add(c),
      remove: (c) => this.classes.delete(c),
      contains: (c) => this.classes.has(c),
    };
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  setAttribute(k, v) { this.attrs = { ...this.attrs, [k]: v }; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  select() { this.selected = true; }
  focus() { this.focused = true; }
}

// textOf is every text in a subtree, as the page would show it.
function textOf(n) {
  if (typeof n === "string") return n;
  return [n.textContent, ...n.children.map(textOf)].join(" ").replace(/\s+/g, " ").trim();
}

function find(n, pred, out = []) {
  if (typeof n === "string") return out;
  if (pred(n)) out.push(n);
  n.children.forEach((c) => find(c, pred, out));
  return out;
}

// buttons finds the buttons of a subtree whose text matches.
function buttons(n, text) {
  return find(n, (x) => x.tag === "button" && (text instanceof RegExp ? text.test(x.textContent) : x.textContent === text));
}

const reply = (status, obj) => ({ status, body: JSON.stringify(obj) });

const STATUS = { ok: true, role: "owner", currency: "GBP", order_prefix: "HL-", test_mode: false, stripe_ready: true, owner_email_set: true, low_stock_threshold: 3, low_stock_hour: "08:00", time_zone: "UTC" };

// load runs the files; a `download` function installs hatamoto.download (the SDK 0.32 bridge) and
// `downloads` lists its calls; a `runInputs` function installs hatamoto.runInputs and `runs` lists its calls; respond(method, path, body, query) returns {status, body}.
// /admin/status is answered here from `status` (merged over STATUS); status: null leaves it to respond.
async function load({ download, runInputs, files = ["common.js", "app.js"], status = {}, respond = () => reply(404, { error: "not found" }), start = true } = {}) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const timers = [];
  let clock = 1000000;
  class FakeDate extends Date { static now() { return clock; } }
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body, query) => {
      routes.push({ method, p, body, query });
      if (status && method === "GET" && p === "/admin/status") return reply(200, { ...STATUS, ...status });
      return respond(method, p, body, query);
    },
  };
  const downloads = [];
  const runs = [];
  if (typeof runInputs === "function") hatamoto.runInputs = (name, inputs) => { runs.push({ name, inputs }); return runInputs(name, inputs); };
  if (typeof download === "function") hatamoto.download = async (a) => { downloads.push(a); return download(a); };
  const ctx = vm.createContext({ document, hatamoto, setTimeout: (fn) => timers.push(fn), Date: FakeDate });
  for (const f of files) vm.runInContext(fs.readFileSync(path.join(UI, f), "utf8"), ctx, { filename: f });
  const get = (expr) => vm.runInContext(expr, ctx);
  if (start) await get("started");
  return { els, routes, downloads, runs, timers, get, tick: (ms) => { clock += ms; }, notice: () => els["#notice"] };
}

// settle lets pending promise chains of the page run.
const settle = () => new Promise((r) => setImmediate(r));

module.exports = { Node, textOf, find, buttons, reply, load, settle, UI, STATUS };
