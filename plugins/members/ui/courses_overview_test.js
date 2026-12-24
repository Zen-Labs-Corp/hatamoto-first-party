// Run with: node ui/courses_overview_test.js
// Loads ui/courses_overview.js and ui/courses.js on a minimal fake DOM and
// checks the helpers and the owner-only Overview view.
"use strict";
const assert = require("node:assert/strict");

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
const O = require("./courses_overview.js");
require("./courses_offers.js");
require("./courses_overview.js");
require("./courses.js");

assert.equal(O.fmtMoney(17800, "eur"), "EUR 178");
assert.equal(O.fmtMoney(8950, "EUR"), "EUR 89.50");
assert.equal(O.fmtMoney(500, "JPY"), "JPY 500");
assert.equal(O.fmtPct(25), "25%");
assert.equal(O.fmtPct(33.333), "33.3%");
assert.equal(O.fmtPct(null), "\u2014");
assert.equal(O.revenueText([]), "0");
assert.equal(O.revenueText([{ currency: "EUR", amount: 17800 }, { currency: "USD", amount: 4000 }]), "EUR 178, USD 40");
assert.equal(O.lessonLine({ n: 3, title: "Intro", students: 1 }), "3. Intro \u00b7 1 student");
assert.equal(O.lessonLine({ n: 4, title: "Next", students: 0 }), "4. Next \u00b7 0 students");

function walk(n, out) {
  out.push(n);
  for (const c of n.children || []) if (c && typeof c === "object") walk(c, out);
  return out;
}
const button = (panel, text) => walk(panel, []).find((n) => n.tag === "button" && n.textContent === text);

(async () => {
  const calls = [];
  const said = [];
  const overview = (title, lessons) => ({
    ok: true, courses: [{ id: 4, title: "Basics" }, { id: 5, title: "More" }],
    course: { id: 4, title, enrolled_30d: 6, revenue: [{ currency: "EUR", amount: 17800 }], finished_pct: 25, lessons },
  });
  let answer = overview("Basics", [{ n: 1, title: "One", students: 3 }, { n: 2, title: "Two", students: 0 }]);
  const api = async (method, path, body, query) => {
    calls.push({ method, path, query });
    if (path === "/admin/courses" && query && query.view === "overview") return answer;
    if (path === "/admin/courses") return { ok: true, mode: "on", mail: "site", courses: [] };
    return { ok: true };
  };
  const run = async (fn) => { try { return await fn(); } catch (e) { said.push(e.message); return undefined; } };
  const deps = { api, el, say: (t) => said.push(t), run, confirmButton: () => el("button"), };

  // An editor has no Overview tab.
  const editor = node("section");
  await globalThis.membersCourses.mount(editor, { ...deps, owner: false });
  assert.ok(!button(editor, "Overview"));

  const panel = node("section");
  await globalThis.membersCourses.mount(panel, { ...deps, owner: true });
  assert.equal(walk(panel, []).find((n) => n.tag === "button").textContent, "Overview", "Overview comes first");
  assert.ok(!calls.some((c) => c.query && c.query.view), "the default view stays Courses");

  await button(panel, "Overview").listeners.click();
  assert.deepEqual(calls.at(-1).query, { view: "overview" });
  let texts = walk(panel, []).map((n) => n.textContent);
  for (const want of ["Enrolled, 30 days", "6", "Revenue, 30 days", "EUR 178", "Finished", "25%",
    "Students still on each lesson (last one reached)", "1. One \u00b7 3 students", "2. Two \u00b7 0 students"]) {
    assert.ok(texts.includes(want), want);
  }

  // Picking another course asks for it.
  answer = overview("More", undefined);
  const select = walk(panel, []).find((n) => n.tag === "select");
  select.value = "5";
  await select.listeners.change();
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(calls.at(-1).query, { view: "overview", course: "5" });
  texts = walk(panel, []).map((n) => n.textContent);
  assert.ok(texts.includes("The lessons could not be read."));

  answer = { ok: true, courses: [] };
  await button(panel, "Overview").listeners.click();
  assert.ok(walk(panel, []).some((n) => n.textContent === "No published course yet."));
  console.log("courses_overview_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
