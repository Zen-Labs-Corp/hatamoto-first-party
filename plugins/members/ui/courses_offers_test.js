// Run with: node ui/courses_offers_test.js
// Loads ui/courses_offers.js and ui/courses.js on a minimal fake DOM and
// checks the helpers, the owner-only Offers and Orders views and their actions.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");

function node(tag) {
  return {
    tag, children: [], listeners: {},
    append(...kids) { this.children.push(...kids); },
    replaceChildren(...kids) { this.children = kids; },
    addEventListener(name, fn) { this.listeners[name] = fn; },
  };
}
global.document = { createElement: node };
const el = (tag, props = {}, ...kids) => {
  const n = Object.assign(node(tag), props);
  for (const kid of kids) n.append(kid);
  return n;
};
const O = require("./courses_offers.js");
require("./courses.js");

assert.equal(O.priceLabel("89.00", "EUR"), "EUR 89.00");
assert.equal(O.priceLabel("0", "EUR"), "Free");
assert.equal(O.priceLabel("0.00", "EUR"), "Free");
assert.equal(O.priceLabel("", "EUR"), "Free");

assert.equal(O.offerStatus({ open: true, free: false, synced: true }), "Open");
assert.equal(O.offerStatus({ open: true, free: false, synced: false }), "Open, Not synced");
assert.equal(O.offerStatus({ open: false, free: true, synced: false }), "Closed");

assert.equal(O.orderStatusLabel("held"), "Waiting for the buyer to sign in");
for (const [s, want] of [["open", "Open"], ["paid", "Paid"], ["expired", "Expired"], ["refunded", "Refunded"], ["withdrawn", "Withdrawn"]]) {
  assert.equal(O.orderStatusLabel(s), want);
}

assert.equal(O.missingLine({ ok: true, mode: "test" }), "Key OK (test mode)");
assert.equal(O.missingLine({ ok: true, mode: "live", missing: [] }), "Key OK (live mode)");
assert.equal(O.missingLine({ ok: true, mode: "test", missing: ["Refunds (write)"] }), "Missing scope: Refunds (write)");
assert.equal(O.missingLine({ ok: false, reason: "refused" }), "Stripe refused the key.");
assert.equal(O.missingLine({ ok: false, reason: "not_configured" }), "Add your Stripe keys in Settings first.");

function walk(n, out) {
  out.push(n);
  for (const c of n.children || []) if (c && typeof c === "object") walk(c, out);
  return out;
}
const button = (panel, text) => walk(panel, []).find((n) => n.tag === "button" && n.textContent === text);

(async () => {
  const calls = [];
  const said = [];
  let ready = false;
  let refundAnswer = { ok: true };
  const api = async (method, path, body, query) => {
    calls.push({ method, path, body, query });
    if (path === "/admin/courses") return { ok: true, mode: "on", mail: "site", courses: [] };
    if (path === "/admin/courses/offers" && method === "GET") {
      return {
        ok: true, stripe: { ready },
        offers: [{ id: 7, kind: "course", title: "Basics", courses: [4], course_titles: ["Basics"], amount: "89.00", currency: "EUR", open: true, free: false, synced: false }],
        courses: [{ id: 4, title: "Basics" }, { id: 5, title: "Advanced" }],
      };
    }
    if (path === "/admin/courses/offers" && method === "POST") return { ok: true, sync: { synced: true } };
    if (path === "/admin/courses/offers/7/sync") return { ok: true, sync: { reason: "refused" } };
    if (path === "/admin/stripe/test") return { ok: true, mode: "test", missing: ["Refunds (write)"] };
    if (path === "/admin/courses/orders") {
      return {
        ok: true,
        orders: [
          { id: 1, created_at: "2027-01-01T12:00:00Z", email: "ana@example.com", title: "Basics", amount: "89.00", currency: "EUR", tax: "17.00", amount_total: "106.00", status: "paid", can_refund: true },
          { id: 2, created_at: "2027-01-02T12:00:00Z", email: "bob@example.com", title: "Basics", amount: "89.00", currency: "EUR", tax: "", amount_total: "", status: "refunded", can_refund: false },
        ],
      };
    }
    if (path === "/admin/courses/orders/1/refund") return refundAnswer;
    return { ok: true };
  };
  const run = async (fn) => { try { return await fn(); } catch (e) { said.push(e.message); return undefined; } };
  const say = (text) => said.push(text);
  // The page's confirm button, without the two-click delay.
  const confirmButton = (label, armed, hint, act) => {
    const b = el("button", { type: "button", textContent: label });
    b.addEventListener("click", act);
    return b;
  };

  // An editor sees neither tab.
  const editor = node("section");
  await globalThis.membersCourses.mount(editor, { api, el, say, run, confirmButton, owner: false });
  assert.ok(!button(editor, "Offers") && !button(editor, "Orders"));

  const panel = node("section");
  await globalThis.membersCourses.mount(panel, { api, el, say, run, confirmButton, owner: true });
  assert.ok(button(panel, "Offers") && button(panel, "Orders"));

  await button(panel, "Offers").listeners.click();
  let all = walk(panel, []);
  const texts = all.map((n) => n.textContent);
  assert.ok(texts.includes("Add your Stripe keys in Settings: paid courses show 'Enrolment opens soon' until then."), "keys warning");
  assert.ok(texts.includes("EUR 89.00") && texts.includes("Open, Not synced") && texts.includes("Basics"));
  const labels = all.filter((n) => n.tag === "label" && n.htmlFor);
  const ids = new Set(all.filter((n) => n.tag !== "label" && n.id).map((n) => n.id));
  for (const l of labels) assert.ok(ids.has(l.htmlFor), `label "${l.textContent}" points at no control`);

  await button(panel, "Check key").listeners.click();
  assert.equal(said.at(-1), "Missing scope: Refunds (write)");

  await button(panel, "Sync").listeners.click();
  assert.equal(said.at(-1), "Stripe refused the change.");

  await button(panel, "Close").listeners.click();
  assert.deepEqual(calls.filter((c) => c.method === "POST" && c.path === "/admin/courses/offers").at(-1).body,
    { id: 7, kind: "course", courses: [4], title: "Basics", amount: "89.00", currency: "EUR", open: false });

  // New bundle.
  all = walk(panel, []);
  const kind = all.find((n) => n.tag === "select" && n.children.some((o) => o.value === "bundle"));
  kind.value = "bundle";
  kind.listeners.change();
  all = walk(panel, []);
  const boxes = all.filter((n) => n.tag === "input" && n.type === "checkbox" && n.value);
  for (const b of boxes) b.checked = true;
  all.find((n) => n.tag === "input" && n.className === "wide").value = "Both";
  all.filter((n) => n.tag === "input" && n.type === "text" && !n.className && !n.maxLength)[0].value = "129";
  await button(panel, "Save").listeners.click();
  const saved = calls.filter((c) => c.method === "POST" && c.path === "/admin/courses/offers").at(-1).body;
  assert.deepEqual(saved, { kind: "bundle", title: "Both", amount: "129", currency: "EUR", open: true, courses: [4, 5] });

  await button(panel, "Edit").listeners.click();
  assert.ok(walk(panel, []).some((n) => n.textContent === "Edit offer"));

  // Orders.
  await button(panel, "Orders").listeners.click();
  all = walk(panel, []);
  const otexts = all.map((n) => n.textContent);
  assert.ok(otexts.includes("EUR 106.00") && otexts.includes("EUR 17.00") && otexts.includes("Refunded") && otexts.includes("2027-01-01"));
  assert.equal(all.filter((n) => n.tag === "button" && n.textContent === "Refund").length, 1, "only a paid order has Refund");
  await button(panel, "Refund").listeners.click();
  assert.deepEqual(calls.find((c) => c.path === "/admin/courses/orders/1/refund"), { method: "POST", path: "/admin/courses/orders/1/refund", body: {}, query: undefined });
  assert.equal(said.at(-1), "Order refunded.");
  refundAnswer = { ok: false, reason: "refused" };
  await button(panel, "Refund").listeners.click();
  assert.equal(said.at(-1), "Stripe refused the refund.");

  for (const file of ["courses_offers.js", "courses.js"]) {
    const src = fs.readFileSync(`${__dirname}/${file}`, "utf8");
    for (const banned of ["innerHTML", "fetch(", "localStorage", "onclick", " style=", ".style."]) {
      assert.ok(!src.includes(banned), `${file} contains ${banned}`);
    }
  }
  console.log("courses_offers_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
