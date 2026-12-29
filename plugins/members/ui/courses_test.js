// Run with: node ui/courses_test.js
// Loads ui/courses.js on a minimal fake DOM and checks the helpers, the two
// views and the three actions (open switch, enrol, revoke).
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
require("./courses_overview.js");
const C = require("./courses.js");

assert.equal(C.summaryLine(14, 2), "14 lessons · 2 free previews");
assert.equal(C.summaryLine(1, 1), "1 lesson · 1 free preview");
assert.equal(C.summaryLine(3, 0), "3 lessons");
assert.equal(C.summaryLine(undefined, undefined), "0 lessons");

assert.deepEqual(C.statusLine({ mode: "auto", mail: "site", stripe_ready: false }), ["Courses: on (automatic)", "Mail: site", "Stripe: no keys yet"]);
assert.deepEqual(C.statusLine({ mode: "on", mail: "postmark", sender_set: false, stripe_ready: true }), ["Courses: on", "Mail: postmark (set a sender email)", "Stripe: keys saved"]);
assert.equal(C.statusLine({ mode: "on", mail: "ses", sender_set: true })[1], "Mail: ses");
assert.equal(C.statusLine(null)[1], "Mail: site");

assert.equal(C.studentLabel({ course_title: "Basics", source: "comp" }), "Basics (comp)");
assert.equal(C.enrolmentState({ active: true }), "");
assert.equal(C.enrolmentState({ active: false }), "ended");
assert.equal(C.enrolmentState({ active: false, revoked_at: "2027-01-01" }), "revoked");

assert.equal(C.lessonWarning(0), "");
assert.equal(C.lessonWarning(undefined), "");
assert.equal(C.lessonWarning(1), "! 1 lesson is public without being a preview");
assert.equal(C.lessonWarning(2), "! 2 lessons are public without being previews");

assert.equal(C.priceText(null), "\u2014");
assert.equal(C.offerWarning(null), "No open offer: nobody can join yet.");
assert.equal(C.offerWarning({ amount: 0, currency: "EUR" }), "");
assert.equal(C.priceText({ amount: 0, currency: "EUR" }), "Free");
assert.equal(C.priceText({ amount: 8900, currency: "EUR" }), "EUR 89");

assert.equal(C.progressLabel({ done: 6, lessons: 14 }), "6 of 14");
assert.equal(C.progressLabel({}), "0 of 0");

function walk(n, out) {
  out.push(n);
  for (const c of n.children || []) if (c && typeof c === "object") walk(c, out);
  return out;
}
const button = (panel, text) => walk(panel, []).find((n) => n.tag === "button" && n.textContent === text);

(async () => {
  const calls = [];
  const said = [];
  let students = [
    { id: 11, email: "ada@example.com", course_title: "Basics", source: "comp", active: true, revoked_at: null, done: 6, lessons: 14, certified: true },
    { id: 12, email: "bob@example.com", course_title: "Basics", source: "comp", active: false, revoked_at: "2027-01-02T00:00:00Z" },
  ];
  const api = async (method, path, body, query) => {
    calls.push({ method, path, body, query });
    if (path === "/admin/courses") {
      return { ok: true, enabled: true, mode: "auto", mail: "site", courses: [{ id: 4, title: "Basics", lessons: 14, previews: 2, students: 1, open: true, public_lessons: 2, price: { amount: 8900, currency: "EUR" } }] };
    }
    if (path === "/admin/courses/students") return { ok: true, students };
    return { ok: true };
  };
  const run = async (fn) => { try { return await fn(); } catch (e) { said.push(e.message); return undefined; } };
  const say = (text) => said.push(text);

  const panel = node("section");
  await globalThis.membersCourses.mount(panel, { api, el, say, run });
  const texts = walk(panel, []).map((n) => n.textContent);
  assert.ok(texts.includes("Basics") && texts.includes("14 lessons · 2 free previews") && texts.includes("Courses: on (automatic) · Mail: site · Stripe: no keys yet"));

  assert.ok(texts.includes("! 2 lessons are public without being previews") && texts.includes("EUR 89"));

  await button(panel, "Open").listeners.click();
  assert.deepEqual(calls.find((c) => c.path === "/admin/courses/4"), { method: "POST", path: "/admin/courses/4", body: { open: false }, query: undefined });

  await button(panel, "Refresh").listeners.click();
  assert.deepEqual(calls.at(-1).query, { refresh: "1" });

  await button(panel, "Students").listeners.click();
  const all = walk(panel, []);
  assert.ok(all.some((n) => n.textContent === "ada@example.com"));
  assert.ok(all.some((n) => n.textContent === "revoked"));
  assert.ok(all.some((n) => n.textContent === "6 of 14 \u00b7 Certificate"), "progress and certificate marker");
  assert.ok(all.some((n) => n.textContent === "0 of 0"));
  assert.equal(all.filter((n) => n.tag === "button" && n.textContent === "Revoke").length, 1, "a revoked row has no Revoke button");
  const options = all.filter((n) => n.tag === "option");
  assert.deepEqual(options.map((o) => [o.value, o.textContent]), [["4", "Basics"]]);
  const labels = all.filter((n) => n.tag === "label");
  const ids = new Set(all.filter((n) => n.tag !== "label" && n.id).map((n) => n.id));
  assert.equal(labels.length, 4);
  for (const l of labels) assert.ok(ids.has(l.htmlFor), `label "${l.textContent}" points at no control`);

  const inputs = all.filter((n) => n.tag === "input");
  const email = inputs.find((n) => n.className === "wide");
  all.find((n) => n.tag === "select").value = "4"; // a real select starts on its first option
  email.value = " grace@example.com ";
  await button(panel, "Enrol").listeners.click();
  const enrol = calls.find((c) => c.path === "/admin/courses/enrol");
  assert.deepEqual(enrol.body, { email: "grace@example.com", course_id: 4 });
  assert.ok(!("until" in enrol.body));

  const until = walk(panel, []).find((n) => n.tag === "input" && n.type === "date");
  until.value = "2027-06-30";
  walk(panel, []).find((n) => n.tag === "select").value = "4";
  walk(panel, []).find((n) => n.tag === "input" && n.className === "wide").value = "ada@example.com";
  await button(panel, "Enrol").listeners.click();
  assert.deepEqual(calls.filter((c) => c.path === "/admin/courses/enrol").at(-1).body, { email: "ada@example.com", course_id: 4, until: "2027-06-30" });

  await button(panel, "Revoke").listeners.click();
  assert.deepEqual(calls.find((c) => c.path === "/admin/courses/enrolments/11/revoke"), { method: "POST", path: "/admin/courses/enrolments/11/revoke", body: {}, query: undefined });

  // A refused enrolment is said, not thrown.
  const refusing = async (method, path) => { if (path === "/admin/courses/enrol") throw new Error("No member with that address. Add them under Members first."); return api(method, path); };
  const p2 = node("section");
  await globalThis.membersCourses.mount(p2, { api: refusing, el, say, run });
  await button(p2, "Students").listeners.click();
  await button(p2, "Enrol").listeners.click();
  assert.ok(said.includes("No member with that address. Add them under Members first."));

  const src = fs.readFileSync(`${__dirname}/courses.js`, "utf8");
  for (const banned of ["innerHTML", "fetch(", "localStorage", "onclick", " style=", ".style."]) {
    assert.ok(!src.includes(banned), `courses.js contains ${banned}`);
  }
  console.log("courses_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
