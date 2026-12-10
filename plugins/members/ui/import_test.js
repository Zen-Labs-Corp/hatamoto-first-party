// Run with: node ui/import_test.js
// Loads ui/import.js without a DOM and checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const h = require("./import.js");

// parseCSV
assert.deepEqual(h.parseCSV("a,b\n1,2\n"), { header: ["a", "b"], rows: [["1", "2"]] });
assert.deepEqual(h.parseCSV("\ufeffa,b\r\n1,2\r\n3,4").rows, [["1", "2"], ["3", "4"]]);
assert.equal(h.parseCSV("\ufeffa,b\r\n").header[0], "a");
assert.deepEqual(h.parseCSV('a,b\n"x, ""y""",2\n').rows, [['x, "y"', "2"]]);
assert.deepEqual(h.parseCSV('a,b\n"line1\nline2",2\n').rows, [["line1\nline2", "2"]]);
assert.deepEqual(h.parseCSV('a,b\n"line1\r\nline2",2\r\n').rows, [["line1\r\nline2", "2"]]);
assert.deepEqual(h.parseCSV("a,b\n1,\n").rows, [["1", ""]]);
assert.deepEqual(h.parseCSV(""), { header: [], rows: [] });
assert.equal(h.parseCSV("a\n1\n\n").rows.length, 2); // a blank line is a row; only the final newline is not

// detectPreset
assert.equal(h.detectPreset(["email", "name", "subscribed_to_emails", "complimentary_plan", "stripe_customer_id"]), "platform-g");
assert.equal(h.detectPreset(["Email", "Active_Subscription", "email_disabled"]), "platform-s");
assert.equal(h.detectPreset(["\ufeffemail", "active_subscription", "email_disabled"]), "platform-s");
assert.equal(h.detectPreset(["mail", "who"]), "generic");

// chunkRows
const meta = { run: "a".repeat(32), file: "m.csv", preset: "generic", mapping: { email: "mail" } };
const enc = (v) => new TextEncoder().encode(JSON.stringify(v)).length;
const rows = [];
for (let i = 0; i < 3000; i++) rows.push([`user${i}@example.com`, "名前".repeat(120), "x".repeat(200)]);
const bodies = h.chunkRows(meta, ["mail", "name", "note"], rows);
assert.ok(bodies.length > 1);
let next = 2;
let total = 0;
bodies.forEach((b, i) => {
  assert.ok(enc(b) <= h.MAX_CHUNK_BYTES, `chunk ${i} is ${enc(b)} bytes`);
  assert.equal(b.chunk, i);
  assert.equal(b.chunks, bodies.length);
  assert.equal(b.first_line, next);
  assert.equal(b.run, meta.run);
  next += b.rows.length;
  total += b.rows.length;
});
assert.equal(total, rows.length);
assert.deepEqual(bodies.flatMap((b) => b.rows), rows);
const many = h.chunkRows(meta, ["mail"], Array.from({ length: 12001 }, (_, i) => [`${i}@example.com`]));
assert.deepEqual(many.map((b) => b.rows.length), [5000, 5000, 2001]);
assert.equal(h.chunkRows(meta, ["mail"], []).length, 1);

// runId
assert.match(h.runId(), /^[0-9a-f]{32}$/);
assert.notEqual(h.runId(), h.runId());

// dryRunLines / importTotal
const counts = {
  by_outcome: { free: 3706, paid_found: 1094, paid_missing: 12, comp: 18, unsubscribed: 402, duplicate: 7, existing: 2 },
  paid_by_tier: { founding: 43, pro: 1051 }, checks: 12,
};
assert.deepEqual(h.dryRunLines(counts, { pro: "Ledger Pro", founding: "Founding" }), [
  ["Free members", "3,706", ""],
  ["Paid, found in Stripe", "1,094", "(Ledger Pro 1,051, Founding 43)"],
  ["Paid, not found in Stripe", "12", "imported as free, listed to check"],
  ["Complimentary", "18", "kept as comp"],
  ["Unsubscribed or bounced", "402", "to the suppression list"],
  ["Duplicates", "9", "merged"],
]);
const compFree = h.dryRunLines({ by_outcome: { free: 2, comp: 0, unsubscribed: 1, paid_unchecked: 1 }, comp_as_free: 2, paid_suppressed: 1 });
assert.deepEqual(compFree.find((l) => l[0] === "Complimentary without a tier or end date"), ["Complimentary without a tier or end date", "2", "imported as free"]);
assert.deepEqual(compFree.find((l) => l[0] === "Unsubscribed or bounced"), ["Unsubscribed or bounced", "2", "to the suppression list, 1 of them paid rows"]);
assert.ok(!counts.comp_as_free && !h.dryRunLines(counts).some((l) => l[0] === "Complimentary without a tier or end date"));
assert.equal(h.importTotal(counts), 3706 + 1094 + 12 + 18 + 402);
const unchecked = h.dryRunLines({ by_outcome: { free: 1, paid_unchecked: 5, invalid: 2 } });
assert.deepEqual(unchecked.find((l) => l[0] === "Paid, not checked"), ["Paid, not checked", "5", "Connect Stripe to match paid subscribers; imported as free"]);
assert.deepEqual(unchecked.find((l) => l[0] === "Invalid addresses"), ["Invalid addresses", "2", "skipped"]);
assert.equal(h.importTotal({ by_outcome: { free: 1, paid_unchecked: 5, invalid: 2 } }), 6);
assert.equal(h.importTotal(null), 0);
assert.deepEqual(h.dryRunLines({ by_outcome: { existing_paid_found: 4, existing: 1 } }).find((l) => l[0] === "Existing members, paid plan added"),
  ["Existing members, paid plan added", "4", "the rest of their record is kept"]);
assert.equal(h.importTotal({ by_outcome: { existing_paid_found: 4 } }), 0);

// parts
assert.equal(h.csvParts(1), 1);
assert.equal(h.csvParts(10000), 1);
assert.equal(h.csvParts(10001), 2);
assert.equal(h.joinParts(["line,email\n1,a\n", "line,email\n2,b\n"]), "line,email\n1,a\n2,b\n");
assert.deepEqual(h.guessMapping(["Email", "Full name", "stripe_customer_id"]), { email: "Email", stripe_customer_id: "stripe_customer_id" });
assert.deepEqual(h.PRESETS, [["platform-s", "Platform S"], ["platform-g", "Platform G"], ["generic", "Generic"]]);

// withRetry
(async () => {
  const waits = [];
  const sleep = async (ms) => waits.push(ms);
  let n = 0;
  const ok = await h.withRetry(async () => { if (++n < 4) { const e = new Error("busy"); e.status = 429; throw e; } return "ok"; }, sleep);
  assert.equal(ok, "ok");
  assert.deepEqual(waits, [1000, 2000, 4000]);
  waits.length = 0;
  await assert.rejects(h.withRetry(async () => { const e = new Error("down"); e.status = 503; throw e; }, sleep), /down/);
  assert.deepEqual(waits, [1000, 2000, 4000, 8000, 16000]);
  waits.length = 0;
  await assert.rejects(h.withRetry(async () => { const e = new Error("no"); e.status = 409; throw e; }, sleep), /no/);
  assert.deepEqual(waits, []);

  // Retry after a failed dry run continues it: the chunks are not sent again (the run refuses them).
  const mk = (tag, props = {}, ...kids) => ({ tag, ...props, kids, on: {}, addEventListener(e, f) { this.on[e] = f; },
    replaceChildren(...k) { this.kids = k; }, append(...k) { this.kids.push(...k); } });
  const find = (n, pred) => (n && pred(n) ? n : ((n && n.kids) || []).map((k) => find(k, pred)).find(Boolean));
  const panel = mk("div");
  const calls = [];
  let dryFails = true;
  const api = async (method, path) => {
    calls.push(path);
    if (path === "/admin/import/dry-run") {
      if (dryFails) { dryFails = false; const e = new Error("Stripe refused"); e.status = 400; throw e; }
      return { done: true, counts: { by_outcome: { free: 1 } } };
    }
    return path === "/admin/import/runs" ? { runs: [] } : { ok: true };
  };
  await globalThis.membersImport.mount(panel, { api, el: mk, say() {}, run: (f) => f(), confirmButton: (l) => mk("button", { textContent: l }), copyField: () => mk("div") });
  const click = async (label) => { const b = find(panel, (n) => n.textContent === label); await b.on.click(); };
  find(panel, (n) => n.tag === "textarea").value = "email\na@example.com\n";
  await click("Use pasted text");
  await click("Check file");
  assert.deepEqual(calls.filter((c) => c !== "/admin/import/runs"), ["/admin/import/chunk", "/admin/import/dry-run"]);
  await click("Retry");
  assert.deepEqual(calls.filter((c) => c !== "/admin/import/runs"), ["/admin/import/chunk", "/admin/import/dry-run", "/admin/import/dry-run"]);
  assert.ok(find(panel, (n) => n.textContent === "Free members"), "the dry run is shown");

  // The paste box and every mapping select are named by a label tied to their id.
  {
    const p2 = mk("div");
    await globalThis.membersImport.mount(p2, { api: async (m, path) => (path === "/admin/import/runs" ? { runs: [] } : { ok: true }), el: mk, say() {}, run: (f) => f(),
      confirmButton: (l) => mk("button", { textContent: l }), copyField: () => mk("div") });
    const all = (n, pred, out = []) => { if (n && typeof n === "object") { if (pred(n)) out.push(n); (n.kids || []).forEach((k) => all(k, pred, out)); } return out; };
    const paste = find(p2, (n) => n.tag === "textarea");
    assert.equal(paste.id, "imp-paste");
    paste.value = "email,name\na@example.com,A\n";
    await find(p2, (n) => n.textContent === "Use pasted text").on.click();
    const preset = find(p2, (n) => n.tag === "select");
    preset.value = "generic";
    await preset.on.change();
    const maps = all(p2, (n) => n.tag === "select" && /^imp-map-/.test(n.id || ""));
    assert.ok(maps.length >= 2, "mapping selects are drawn");
    const labels = all(p2, (n) => n.tag === "label");
    for (const id of ["imp-paste", ...maps.map((m) => m.id)]) {
      assert.ok(labels.some((l) => l.htmlFor === id), `label for ${id}`);
    }
  }

  // The read-only dry-run CSV text box is named by a label too.
  {
    const p3 = mk("div");
    globalThis.hatamoto = { route: async () => ({ status: 200, body: "line,email\n1,a@example.com\n" }) };
    await globalThis.membersImport.mount(p3, { api, el: mk, say() {}, run: (f) => f(), confirmButton: (l) => mk("button", { textContent: l }), copyField: () => mk("div") });
    find(p3, (n) => n.tag === "textarea").value = "email\na@example.com\n";
    await find(p3, (n) => n.textContent === "Use pasted text").on.click();
    await find(p3, (n) => n.textContent === "Check file").on.click();
    await find(p3, (n) => n.textContent === "Download dry-run CSV").on.click();
    const area = find(p3, (n) => n.tag === "textarea" && n.readOnly);
    assert.ok(area && area.id, "the CSV text box has an id");
    assert.ok(find(p3, (n) => n.tag === "label" && n.htmlFor === area.id), "label for the CSV text box");
  }

  // source scan
  const src = fs.readFileSync(`${__dirname}/import.js`, "utf8");
  for (const banned of ["innerHTML", "fetch(", "Blob", "download", "localStorage", "onclick", " style="]) {
    assert.ok(!src.includes(banned), `import.js contains ${banned}`);
  }
  console.log("import_test ok");
})();

// stripeLine / runStateLabel
assert.equal(h.stripeLine(true, { ok: false, reason: "refused" }), "refused");
assert.equal(h.stripeLine(true, null), "refused");
assert.equal(h.stripeLine(true, { ok: true }), "on");
assert.equal(h.stripeLine(false), "off");
assert.equal(h.runStateLabel("checking"), "Stripe check not finished");
assert.equal(h.runStateLabel("done"), "done");
