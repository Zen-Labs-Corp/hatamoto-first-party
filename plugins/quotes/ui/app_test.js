// Run with: node ui/app_test.js
// Loads ui/app.js with a minimal fake DOM and checks photoLine.
"use strict";
const assert = require("node:assert/strict");

class Node {
  constructor(tag) { this.tag = tag; this.children = []; }
  append(...kids) { this.children.push(...kids); }
  addEventListener(type, fn) { (this.listeners ??= {})[type] = fn; }
  replaceChildren() {}
  classList = { toggle() {} };
}
global.document = { createElement: (tag) => new Node(tag), querySelector: () => new Node("div") };
global.hatamoto = { ready: new Promise(() => {}) };
const { photoLine, clashBadge, requestValues, applyTemplateTo, sendHoldOffer, sendBody, quoteButtons, qs, state } = require("./app.js");

// No photos: no "Photos: 0" line.
assert.equal(photoLine({ photo_count: 0, form_slug: "quote-request" }), null);
assert.equal(photoLine({ form_slug: "quote-request" }), null);
// Photos but no admin link on this host: the plain note.
assert.equal(photoLine({ photo_count: 2, submission_id: "s1", form_slug: "quote-request" }).textContent, "Photos: 2 (Forms > quote-request)");

// The clash note shows from two open enquiries on the same date.
assert.equal(clashBadge(2), "2 enquiries for this date");
assert.equal(clashBadge(1), "");
assert.equal(clashBadge(0), "");
assert.equal(clashBadge(undefined), "");

// Empty values are skipped; units use the site's label; a clash joins the date row.
assert.deepEqual(requestValues({ asked_date: null, units: null, resource: "", budget: "" }), []);
const rows = requestValues({ asked_date: "2027-06-12", clash: 3, resource: "north hall", resource_name: "North Hall", units: 110, units_label: "Guests", budget: "20k" });
assert.deepEqual(rows.map((r) => r[0]), ["Date asked", "Space", "Guests", "Budget"]);
assert.ok(rows[0][1].endsWith("(3 enquiries for this date)"));
assert.equal(rows[1][1], "North Hall");
assert.equal(requestValues({ units: 5 })[0][0], "Units");

// A request with no quote: the new draft is at rev 1, so the template is applied with rev 1.
(async () => {
  const calls = [];
  global.hatamoto.route = async (method, path, body) => {
    calls.push([method, path, body]);
    if (path === "/admin/requests/7/quote") return { status: 200, body: JSON.stringify({ id: 42 }) };
    if (path === "/admin/quotes/42/template") return { status: 200, body: JSON.stringify({ unpriced: 0 }) };
    return { status: 500, body: "{}" }; // the reload after applying is not under test
  };
  await applyTemplateTo({ id: 7, quote: null }, 3);
  const apply = calls.find((c) => c[1] === "/admin/quotes/42/template");
  assert.ok(apply, "template route called");
  assert.deepEqual(apply[2], { template_id: 3, rev: 1 });
})().catch((e) => { console.error(e); process.exit(1); });

// Send hold box: offered only for a request with a date and a space, not yet holding one.
const asked = { asked_date: "2030-03-02", resource_slug: "hall", hold_on_send: true, hold_days: 7 };
assert.equal(sendHoldOffer(asked, []), null);
assert.equal(sendHoldOffer({ ...asked, asked_date: "" }, [{}]), null);
assert.equal(sendHoldOffer({ ...asked, resource_slug: "" }, [{}]), null);
assert.equal(sendHoldOffer({ ...asked, has_date: true }, [{}]), null);
assert.deepEqual(sendHoldOffer(asked, [{}]), { checked: true, days: 7 });
assert.deepEqual(sendHoldOffer({ ...asked, hold_on_send: false }, [{}]), { checked: false, days: 7 });
assert.deepEqual(sendBody(3, asked, true), { rev: 3, hold: { resource: "hall", date: "2030-03-02" } });
assert.deepEqual(sendBody(3, asked, false), { rev: 3 });

// The hold box keeps the owner's choice when the editor repaints.
state.request = asked;
state.resources = [{}];
qs.doc = { can_send: { ok: true }, draft: {}, latest: null, sent: [] };
qs.draft = {};
quoteButtons({});
assert.equal(qs.holdBox.checked, true);
qs.holdBox.checked = false;
qs.holdBox.listeners.change();
quoteButtons({});
assert.equal(qs.holdBox.checked, false, "unticked box survives a repaint");
qs.holdBox.checked = true;
qs.holdBox.listeners.change();
quoteButtons({});
assert.equal(qs.holdBox.checked, true);
