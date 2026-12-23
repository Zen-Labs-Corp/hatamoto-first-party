// Run with: node ui/print_test.js
// Loads app.js and inbox.js into one context, as the page does, and checks the
// print view never keeps a patient's answers once the page moves on.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

class Fake {
  constructor() { this.hidden = false; this.children = []; this.classList = { toggle() {}, add: (c) => (this.cls.add(c)), remove: (c) => (this.cls.delete(c)) }; this.cls = new Set(); }
  replaceChildren(...k) { this.children = k; }
  append(...k) { this.children.push(...k); }
  scrollIntoView() {}
}
const nodes = {};
const body = new Fake();
const ctx = vm.createContext({
  document: { body, querySelector: (s) => (nodes[s] ||= new Fake()), createTextNode: (t) => ({ t }) },
  DOMParser: class { parseFromString() { return { querySelector: () => null }; } },
  location: { hash: "" },
  console,
});
for (const f of ["app.js", "inbox.js"]) vm.runInContext(fs.readFileSync(path.join(__dirname, f), "utf8"), ctx, { filename: f });
const run = (src) => vm.runInContext(src, ctx);

// Every way off a printed response clears the print view.
const prime = () => {
  nodes["#pti-printbody"] = Object.assign(new Fake(), { children: ["patient A answers"] });
  nodes["#pti-printview"] = new Fake();
  nodes["#pti-printview"].hidden = false;
  body.cls.add("printing");
};
const cleared = () => {
  assert.deepEqual(nodes["#pti-printbody"].children, []);
  assert.equal(nodes["#pti-printview"].hidden, true);
  assert.equal(body.cls.has("printing"), false);
};

prime(); run("closePrint()"); cleared();

prime();
run("call = async () => { throw new Error('x'); }");
run("openResponse(2, { replaceChildren() {} })").catch(() => {}).then(() => {
  cleared();
  prime();
  run("OPENERS.forms = () => {}; OPENERS.send = () => {};");
  run('showTab("send")'); cleared();
  prime();
  run("call = async () => { throw new Error('x'); }; run = async () => null;");
  return run("openInbox()");
}).then(() => { cleared(); console.log("print_test ok"); });
