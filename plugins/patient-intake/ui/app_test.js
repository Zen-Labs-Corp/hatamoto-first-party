// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

class FakeNode {
  constructor(tag) { this.tagName = tag; this.children = []; this.dataset = {}; this.hidden = false; this.listeners = {}; }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.listeners[type] = fn; }
}
globalThis.document = { createElement: (tag) => new FakeNode(tag), querySelector: () => new FakeNode("div") };

const { TABS, TYPE_LABELS, PROPS_BY_TYPE, moveItem, fieldSummary, toMonths, fromMonths, linesToList, canWrite, state, formBody, keyLine, pairingResult, sendable, keyFromLabel, stripPins } = require("./app.js");

assert.deepEqual(TABS, ["inbox", "forms", "send", "readers", "settings"]);

// 13 types with display names
assert.equal(Object.keys(TYPE_LABELS).length, 13);
assert.deepEqual(Object.values(TYPE_LABELS), [
  "Short text", "Long text", "Choice", "Several choices", "Yes / no", "Date", "Number", "Phone", "Email",
  "Address", "Scale", "Consent", "Typed signature",
]);

// props beyond type, key, label, help and required: the plan's field model
assert.deepEqual(PROPS_BY_TYPE, {
  text: [], textarea: [], date: [], number: [], phone: [], email: [], address: [], signature: [],
  choice: ["options", "flag_if"], multi: ["options", "flag_if"],
  yesno: ["more_on", "flag_if"], scale: ["buckets", "flag_if"], consent: ["text"],
});
assert.deepEqual(Object.keys(PROPS_BY_TYPE).sort(), Object.keys(TYPE_LABELS).sort());

// moveItem
assert.deepEqual(moveItem(["a", "b", "c"], 1, -1), ["b", "a", "c"]);
assert.deepEqual(moveItem(["a", "b", "c"], 1, 1), ["a", "c", "b"]);
assert.deepEqual(moveItem(["a", "b", "c"], 0, -1), ["a", "b", "c"]);
assert.deepEqual(moveItem(["a", "b", "c"], 2, 1), ["a", "b", "c"]);
const list = ["a", "b"];
moveItem(list, 0, 1);
assert.deepEqual(list, ["a", "b"]);

// fieldSummary
assert.equal(fieldSummary({ type: "text", label: "Where is the problem?", required: true }), "Short text \u00b7 required");
assert.equal(fieldSummary({ type: "textarea", label: "Goal" }), "Long text \u00b7 optional");
assert.equal(fieldSummary({ type: "choice", label: "Visit", options: ["a", "b"], required: true }), "Choice \u00b7 2 options \u00b7 required");
assert.equal(fieldSummary({ type: "yesno", label: "Q", flag_if: "yes", more_on: "yes" }), "Yes / no \u00b7 flag if yes \u00b7 \"tell us more\" on yes \u00b7 optional");

// retention units
assert.equal(toMonths(8, "years"), 96);
assert.equal(toMonths(18, "months"), 18);
assert.deepEqual(fromMonths(96), { n: 8, unit: "years" });
assert.deepEqual(fromMonths(18), { n: 18, unit: "months" });
assert.deepEqual(fromMonths(6), { n: 6, unit: "months" });

assert.deepEqual(linesToList(" a \n\n b\n  \nc "), ["a", "b", "c"]);
assert.deepEqual(linesToList(""), []);

assert.equal(canWrite({ role: "owner" }), true);
assert.equal(canWrite({ role: "editor" }), false);
assert.equal(canWrite(null), false);

assert.equal(keyFromLabel("Where is the problem?", []), "where_is_the_problem");
assert.equal(keyFromLabel("Pain", ["pain"]), "pain_2");
assert.equal(keyFromLabel("123", []), "question");

console.log("ui tests ok");

// stripPins: a published version loads into the editor without text_version
{
  const live = { version: 1, steps: [{ title: "", fields: [{ key: "ok", type: "consent", label: "OK", text: "privacy", text_version: 3 }, { key: "n", type: "text", label: "N" }] }] };
  const out = stripPins(live);
  assert.equal(JSON.stringify(out).includes("text_version"), false);
  assert.equal(out.steps[0].fields[0].text, "privacy");
  assert.deepEqual(stripPins({ version: 1 }), { version: 1 });
}

// keyLine shows only the prefix, never a full key
assert.equal(keyLine("ok", "ab12cd"), "ab12cd (shown once)");
assert.equal(keyLine("none", ""), "No key yet.");
assert.match(keyLine("unreadable", ""), /cannot be read any more/);

// pairingResult is the inline line for "Test the link"
assert.deepEqual(pairingResult({ ok: true, paired: true, message: "Working" }), { text: "Working", error: false });
assert.deepEqual(pairingResult({ ok: true, paired: false, message: "Not paired" }), { text: "Not paired", error: true });
assert.deepEqual(pairingResult(undefined, new Error("Owner only")), { text: "Owner only", error: true });
assert.deepEqual(pairingResult({ ok: true, paired: true }), { text: "The link is working.", error: false });
assert.deepEqual(pairingResult({ ok: true, paired: false }), { text: "Unavailable right now.", error: true });

// sendable keeps live forms only
assert.deepEqual(sendable([{ slug: "a", status: "live" }, { slug: "b", status: "draft" }, { slug: "c", status: "archived" }]), [{ slug: "a", status: "live" }]);
assert.deepEqual(sendable(undefined), []);

// formBody carries short_form as the builder holds it
state.meta = { title: " T ", slug: "t", keepN: "", keepUnit: "years", valid: "12" };
state.def = { steps: [] };
state.form = { short_form: true, site_start: false };
assert.deepEqual(formBody(), { title: "T", slug: "t", retention_months: null, valid_months: 12, short_form: true, site_start: false, definition: { steps: [] } });
state.form.short_form = false;
assert.equal(formBody().short_form, false);
