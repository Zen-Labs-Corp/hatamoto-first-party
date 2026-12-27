// Run with: node ui/people_test.js
// Loads ui/people.js without a DOM and checks the pure helpers, then mounts
// the tab on a tiny fake DOM to check that an opened value is not kept.
"use strict";
const assert = require("node:assert/strict");
const p = require("./people.js");

assert.equal(p.detailsLabel({ details: ["medical note", "missing emergency contact"] }), "medical note, missing emergency contact");
assert.equal(p.detailsLabel({ details: ["complete"] }), "complete");
assert.equal(p.detailsLabel({}), "complete");

const chips = p.chipList({ all: 5, groups: [{ name: "U9", count: 2 }, { name: "Senior", count: 1 }], unpaid: 1, no_photo: 3 });
assert.deepEqual(chips.map(p.chipText), ["All 5", "U9 2", "Senior 1", "Unpaid 1", "No photo consent 3"]);
assert.deepEqual(chips.map((c) => c.filter), ["", "U9", "Senior", "unpaid", "no_photo"]);
assert.deepEqual(p.chipList(undefined).map(p.chipText), ["All 0", "Unpaid 0", "No photo consent 0"]);

assert.equal(p.openedText({ state: "open", value: "asthma" }), "asthma");
assert.equal(p.openedText({ state: "open", value: "{}", emergency: { name: "Kai", phone: "555" } }), "Kai 555");
assert.equal(p.openedText({ state: "cannot_open" }), p.STR.cannotOpen);
assert.equal(p.openedText(undefined), p.STR.cannotOpen);

const base = "/api/v1/p/members/admin/members?view=trip_sheet";
assert.equal(p.tripAddress(base, "", ""), base);
assert.equal(p.tripAddress(base, "group", "Under 9"), `${base}&group=Under%209`);
assert.deepEqual(p.tiersOf([{ tier: "family", tier_name: "Family" }, { tier: "family" }, { tier: "" }, { tier: "solo" }]), [{ slug: "family", name: "Family" }, { slug: "solo", name: "solo" }]);

// A fake DOM: enough to mount, click Open and Hide, and read the text back.
class Node {
  constructor(tag) { this.tag = tag; this.children = []; this.handlers = {}; this.textContent = ""; }
  append(...k) { this.children.push(...k); }
  replaceChildren(...k) { this.children = k; }
  addEventListener(ev, fn) { this.handlers[ev] = fn; }
  all(out = []) { out.push(this); for (const c of this.children) if (c instanceof Node) c.all(out); return out; }
}
const el = (tag, props = {}, ...kids) => { const n = Object.assign(new Node(tag), props); n.append(...kids); return n; };
const texts = (root) => root.all().map((x) => x.textContent).join("|");
const find = (root, text) => root.all().find((x) => x.tag === "button" && x.textContent === text);

(async () => {
  const calls = [];
  const api = async (method, path, body, query) => {
    calls.push({ method, path, body, query });
    if (method === "POST") return { ok: true, state: "open", value: "SENTINEL-note" };
    return { people: [{ id: 4, name: "Sam", group: "U9", tier: "family", tier_name: "Family", payer: "Ada", payment: "Paid", has_medical: true, has_emergency: false, details: ["medical note"] }],
      total: 1, page: 1, page_size: 50, counts: { all: 1, groups: [{ name: "U9", count: 1 }], unpaid: 0, no_photo: 1 } };
  };
  const panel = new Node("section");
  const deps = { api, el, say() {}, run: (f) => f(), copyField: (v) => el("span", { textContent: v }), csvPath: "/csv?view=people", tripPath: base, canOpen: true };
  await p.mount(panel, deps);
  assert.match(texts(panel), /Sam/);
  assert.match(texts(panel), /medical note/);
  assert.ok(find(panel, p.STR.openMedical));
  assert.equal(find(panel, p.STR.openEmergency), undefined, "no emergency detail on file, no button");
  assert.deepEqual(calls[0].query, { view: "people", page: "1" });

  await find(panel, p.STR.openMedical).handlers.click();
  assert.deepEqual(calls[1], { method: "POST", path: "/admin/members", body: { id: 4, field: "medical" }, query: { view: "person_open" } });
  assert.match(texts(panel), /SENTINEL-note/);
  find(panel, p.STR.hide).handlers.click();
  assert.doesNotMatch(texts(panel), /SENTINEL-note/, "Hide clears the value");

  // Leaving and re-entering the tab rebuilds the panel: nothing is kept.
  await find(panel, p.STR.openMedical).handlers.click();
  await p.mount(panel, deps);
  assert.doesNotMatch(texts(panel), /SENTINEL-note/);

  // Without the right role there are no open buttons and no trip sheet.
  const plain = new Node("section");
  await p.mount(plain, { ...deps, canOpen: false });
  assert.equal(find(plain, p.STR.openMedical), undefined);
  assert.equal(find(plain, p.STR.tripSheet), undefined);
  assert.ok(find(plain, p.STR.exportCsv));
  console.log("people ok");
})();
