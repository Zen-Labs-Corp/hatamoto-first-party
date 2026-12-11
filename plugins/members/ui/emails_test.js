// Run with: node ui/emails_test.js
// Loads ui/emails.js without a DOM and checks the pure helpers, then draws the
// tab on a minimal fake DOM against a stubbed API.
"use strict";
const assert = require("node:assert/strict");
const E = require("./emails.js");

assert.equal(E.emNumber(4812), "4,812");
assert.equal(E.emNumber(0), "0");
assert.equal(E.emNumber(1234567), "1,234,567");
assert.equal(E.emNumber(undefined), "0");

assert.equal(E.scheduleLabel("2026-12-10T07:00:00Z", true), "Scheduled, Thu 07:00");
assert.equal(E.scheduleLabel("garbage", true), "Scheduled");
assert.equal(E.timeLabel("2026-12-10T07:05:00Z", true), "07:05");
assert.equal(E.shortDate("2026-11-28T09:00:00Z", true), "28 Nov");

assert.equal(E.audienceLabel({ kind: "everyone" }), "Everyone");
assert.equal(E.audienceLabel({ kind: "paid" }), "Paid");
assert.equal(E.audienceLabel({ kind: "list", value: "weekly" }), "List: weekly");
assert.equal(E.audienceLabel({ kind: "source", value: "/posts/a" }), "Source: /posts/a");
assert.equal(E.audienceKey({ kind: "label", value: "vip" }), "label:vip");
assert.equal(E.audienceKey({ kind: "free" }), "free:");

assert.equal(E.stateLabel({ state: "sending", progress_pct: 62 }), "Sending 62%");
assert.equal(E.stateLabel({ state: "done", finished_at: "2026-11-28T09:00:00Z" }), "Sent 28 Nov");
assert.equal(E.stateLabel({ state: "done", finished_at: "2026-11-28T09:00:00Z", unknown: 3 }), "Sent 28 Nov, 3 unconfirmed");
assert.equal(E.stateLabel({ state: "planned", mode: "on_publish" }), "Waiting for publish");
assert.equal(E.stateLabel({ state: "planned", mode: "now" }), "Planned");
assert.equal(E.opensLabel({ state: "done", sent: 1106, opens_pct: 61 }), "61%");
assert.equal(E.opensLabel({ state: "sending", sent: 0 }), "-");

assert.equal(E.blockLine("Set a postal address in Settings first."), "Send blocked: set a postal address in Settings first.");
assert.equal(E.blockLine(""), "");
assert.equal(E.providerLine("postmark", true), "Sending from Postmark. Postal address set.");
assert.equal(E.providerLine("site", false), "Sending from site mail. Postal address missing.");

assert.match(E.explainAudience({ kind: "everyone" }), /^Everyone: paid get the full post, free get the preview and a subscribe link$/);
assert.match(E.explainAudience({ kind: "free" }), /preview/);
assert.deepEqual(E.modesFor({ status: "scheduled" }), { none: true, now: false, on_publish: true });
assert.deepEqual(E.modesFor({ status: "published" }), { none: true, now: true, on_publish: false });
assert.deepEqual(E.modesFor({ status: "draft" }), { none: true, now: false, on_publish: false });
assert.deepEqual(E.modesFor(null), { none: true, now: false, on_publish: false });

const steps = E.whatHappens({ status: "scheduled" }, 4812);
assert.equal(steps.length, 5);
assert.match(steps[0], /goes live/);
assert.equal(steps[1], "4,812 emails go out through your email provider");
assert.match(E.whatHappens({ status: "published" }, 1)[1], /^1 email goes out/);
assert.match(E.whatHappens(null, null)[1], /^Emails go out/);

assert.equal(E.testToValue({ test_to: "a@example.com" }), "a@example.com");
assert.equal(E.testToValue({}), "");
assert.equal(E.testToValue(null), "");
assert.deepEqual(E.listRows([{ id: 3, name: "Newsletter", description: "Monthly note", count: 5, default_on: true }, { id: 4, name: "Weekly", count: 0 }]),
  [{ id: 3, name: "Newsletter", description: "Monthly note", count: 5, def: true }, { id: 4, name: "Weekly", description: "", count: 0, def: false }]);
assert.deepEqual(E.listRows(undefined), []);

// ---- Draw the tab on a fake DOM.
class Node {
  constructor(tag, props) {
    this.tag = tag; this.children = []; this.handlers = {};
    Object.assign(this, props);
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  get options() { return this.find((n) => n.tag === "option").filter((n) => n !== this); }
  // A select shows its first option until a value is set, as a browser does.
  get value() { return this._v !== undefined ? this._v : this.tag === "select" ? (this.options[0] || {}).value : this._p; }
  set value(v) { if (this.tag === "select") this._v = v; else this._p = v; }
  text() { return (this.textContent || "") + this.children.map((c) => (typeof c === "string" ? c : c.text())).join(""); }
  find(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) if (typeof c !== "string") c.find(pred, out);
    return out;
  }
}
const el = (tag, props = {}, ...kids) => { const n = new Node(tag, props); n.append(...kids); return n; };

async function draw(emails, segments, lists) {
  const calls = [];
  const said = [];
  const api = async (method, path, body, query) => {
    calls.push({ method, path, body, query });
    if (path === "/admin/emails" && method === "GET") return emails;
    if (path === "/admin/segments") return segments;
    if (path === "/admin/lists" && method === "GET") {
      if (lists === "forbidden") { const e = new Error("Not allowed."); e.status = 403; throw e; }
      return { ok: true, lists: lists || [] };
    }
    return { ok: true };
  };
  const root = el("section");
  await E.renderEmails(root, { api, el, say: (m, bad) => said.push([m, bad]), run: (fn) => fn() });
  return { root, calls, said };
}

const segments = {
  segments: [
    { group: "built-in", name: "Everyone", audience: { kind: "everyone" }, count: 4812 },
    { group: "built-in", name: "Paid members", audience: { kind: "paid" }, count: 1106 },
    { group: "list", name: "Weekly", audience: { kind: "list", value: "weekly" }, count: 700 },
    { group: "saved", name: "Readers", audience: { kind: "source", value: "/posts/a" }, count: 12 },
  ],
};
const base = {
  ok: true, ready: true, block: "", provider: "postmark", postal_set: true,
  posts: [{ id: "e1", title: "Roaster margins", status: "scheduled", scheduled_at: "2026-12-10T07:00:00Z" }],
  issues: [
    { id: 4, entity_id: "e9", title: "Smaller batches", audience: { kind: "paid" }, mode: "now", state: "done", finished_at: "2026-11-28T09:00:00Z", sent: 1106, opens_pct: 61, unknown: 0 },
    { id: 5, entity_id: "e8", title: "Margins", audience: { kind: "everyone" }, mode: "now", state: "sending", progress_pct: 62, sent: 3010, opens_pct: 0, unknown: 0 },
    { id: 6, entity_id: "e7", title: "Next", audience: { kind: "list", value: "weekly" }, mode: "on_publish", state: "planned", sent: 0, unknown: 0 },
  ],
};

(async () => {
  let { root, calls } = await draw(base, segments);
  const text = root.text();
  for (const want of ["Sending from Postmark. Postal address set.", "Sending 62%", "Sent 28 Nov", "61%", "List: weekly", "Everyone (4,812)", "Roaster margins (scheduled)", "Don't send", "Send now", "Send when published", "Send test"]) {
    assert.ok(text.includes(want), `missing ${want}`);
  }
  assert.ok(!text.includes("Send blocked"));
  {
    // Every select and the main panel's inputs are named by a label tied to their id.
    const labels = root.find((n) => n.tag === "label");
    const named = (id) => labels.some((l) => l.htmlFor === id && (l.textContent || "").length > 0);
    const selects = root.find((n) => n.tag === "select");
    assert.deepEqual(selects.map((s) => s.id), ["em-post", "em-to", "em-test-variant"]);
    for (const id of [...selects.map((s) => s.id), "em-value", "em-test-to"]) {
      assert.ok(root.find((n) => n.id === id).length === 1, `${id} is unique`);
      assert.ok(named(id), `label for ${id}`);
    }
  }
  const save = root.find((n) => n.tag === "button" && n.textContent === "Save")[0];
  assert.equal(save.disabled, false);
  // Cancel only on the planned issue.
  assert.equal(root.find((n) => n.tag === "button" && n.textContent === "Cancel").length, 1);

  // Stop on the started and sending issues only; a pause note shows on its row.
  assert.equal(root.find((n) => n.tag === "button" && n.textContent === "Stop").length, 1);
  assert.equal(E.stateLabel({ state: "stopped" }), "Stopped");
  {
    const paused = { ...base, issues: base.issues.map((i) => (i.id === 5 ? { ...i, paused_reason: "Sending is paused: gone." } : i)) };
    const d = await draw(paused, segments);
    assert.ok(d.root.text().includes("Sending is paused: gone."));
    assert.ok(!d.root.text().includes("Send blocked"));
    assert.equal(d.root.find((n) => n.tag === "button" && n.textContent === "Save")[0].disabled, false);
    await d.root.find((n) => n.tag === "button" && n.textContent === "Stop")[0].handlers.click();
    assert.ok(d.calls.some((c) => c.method === "POST" && c.path === "/admin/emails/5/stop"));
  }

  // Pick the scheduled post: Send when published is chosen, Send now is off.
  const select = root.find((n) => n.tag === "select")[0];
  select.value = "e1";
  select.handlers.change();
  const radios = root.find((n) => n.tag === "input" && n.type === "radio");
  const by = Object.fromEntries(radios.map((r) => [r.value, r]));
  assert.equal(by.on_publish.checked, true);
  assert.equal(by.now.disabled, true);
  assert.ok(root.text().includes("Status: Scheduled, "));
  assert.ok(root.text().includes("4,812 emails go out"));

  // Save sends the plan.
  await save.handlers.click();
  const plan = calls.find((c) => c.path === "/admin/emails/plan");
  assert.deepEqual(plan.body, { entity_id: "e1", mode: "on_publish", audience: { kind: "everyone" } });

  // A saved source segment sends its own value, not the empty free-text field.
  ({ root, calls } = await draw(base, segments));
  const [postSel, toSel] = root.find((n) => n.tag === "select");
  postSel.value = "e1";
  postSel.handlers.change();
  toSel.value = "source:/posts/a";
  toSel.handlers.change();
  await root.find((n) => n.tag === "button" && n.textContent === "Save")[0].handlers.click();
  assert.deepEqual(calls.find((c) => c.path === "/admin/emails/plan").body.audience, { kind: "source", value: "/posts/a" });

  // Blocked: the line shows and Save is off.
  ({ root } = await draw({ ...base, ready: false, block: "Set a postal address in Settings first.", postal_set: false }, segments));
  assert.ok(root.text().includes("Send blocked: set a postal address in Settings first."));
  assert.ok(root.text().includes("Postal address missing."));
  assert.equal(root.find((n) => n.tag === "button" && n.textContent === "Save")[0].disabled, true);

  // The test field is prefilled; its placeholder is not an example address.
  {
    const d = await draw({ ...base, test_to: "me@example.com" }, segments);
    const field = d.root.find((n) => n.tag === "input" && n.type === "email")[0];
    assert.equal(field.value, "me@example.com");
    assert.equal(field.placeholder, "Your email address");
  }

  // Lists panel: owners see it, with an add row; an editor (403) sees nothing.
  {
    const lists = [{ id: 3, name: "Newsletter", description: "Monthly note", count: 5, default_on: true }, { id: 4, name: "Weekly", count: 2, default_on: false }];
    const d = await draw(base, segments, lists);
    const t = d.root.text();
    assert.ok(t.includes("Email lists") && t.includes("Readers choose their lists"));
    const names = d.root.find((n) => n.tag === "input" && n.type === "text" && !n.hidden).map((n) => n.value);
    assert.deepEqual(names.slice(0, 4), ["Newsletter", "Monthly note", "Weekly", ""]);
    // Every control sits in a label.
    const inLabels = d.root.find((n) => n.tag === "label").flatMap((l) => l.find((n) => n.tag === "input"));
    assert.equal(d.root.find((n) => n.tag === "input" && (n.type === "text" || n.type === "checkbox") && !n.hidden).filter((n) => !inLabels.includes(n)).length, 0);
    const saves = d.root.find((n) => n.tag === "button" && n.textContent === "Save");
    await saves[1].handlers.click(); // saves[0] is the plan Save
    assert.deepEqual(d.calls.find((c) => c.path === "/admin/lists/3").body, { name: "Newsletter", description: "Monthly note", default_on: true });
    const del = d.root.find((n) => n.tag === "button" && n.textContent === "Delete")[0];
    await del.handlers.click();
    assert.ok(!d.calls.some((c) => c.path.endsWith("/delete")), "the first click only asks");
    await del.handlers.click();
    assert.ok(d.calls.some((c) => c.method === "POST" && c.path === "/admin/lists/3/delete"));
    await d.root.find((n) => n.tag === "button" && n.textContent === "Add list")[0].handlers.click();
    assert.deepEqual(d.calls.find((c) => c.method === "POST" && c.path === "/admin/lists").body, { name: "", description: "", default_on: true });
  }
  {
    const d = await draw(base, segments, "forbidden");
    assert.ok(!d.root.text().includes("Email lists"));
    assert.equal(d.said.length, 0);
  }

  // No provider key field anywhere.
  assert.equal(root.find((n) => n.tag === "input" && /key|token|secret/i.test(n.name || n.placeholder || "")).length, 0);
  console.log("emails ui: ok");
})().catch((e) => { console.error(e); process.exit(1); });
