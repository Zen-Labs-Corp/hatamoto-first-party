// Run with: node ui/podcast_test.js
// Loads ui/podcast.js without a DOM and checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const p = require("./podcast.js");

const cats = [{ name: "Arts", sub: ["Books", "Food"] }, { name: "True Crime", sub: null }];

assert.equal(p.checkIcon("ok"), "✓");
assert.equal(p.checkIcon("warn"), "!");
assert.equal(p.checkIcon("fail"), "✗");
assert.equal(p.checkIcon("other"), "?");

assert.deepEqual(p.subcategories(cats, "Arts"), ["Books", "Food"]);
assert.deepEqual(p.subcategories(cats, "True Crime"), []);
assert.deepEqual(p.subcategories(cats, "Nope"), []);
assert.deepEqual(p.subcategories(undefined, "Arts"), []);

assert.equal(p.validEmail("show@example.org"), true);
assert.equal(p.validEmail(" show@example.org "), true);
assert.equal(p.validEmail("show@example"), false);
assert.equal(p.validEmail("a b@example.org"), false);
assert.equal(p.validEmail(""), false);

const out = p.showPayload({
  title: "  Example Show ", content_type: "episode", category: "Arts", subcategory: "Food", explicit: "yes",
  show_type: "serial", locked: true, owner_email: "show@example.org", stray: "x",
}, cats);
assert.equal(out.title, "Example Show");
assert.equal(out.subcategory, "Food");
assert.equal(out.explicit, true);
assert.equal(out.locked, true);
assert.equal(out.show_type, "serial");
assert.equal(out.stray, undefined);
assert.equal(out.description, "");
assert.equal(out.author_field, "");
assert.equal(p.showPayload({ author_field: " speaker " }, cats).author_field, "speaker");
assert.equal(Object.keys(out).length, 17);
// A subcategory of another category, or without one, is dropped; switches default off.
assert.equal(p.showPayload({ category: "True Crime", subcategory: "Food" }, cats).subcategory, "");
assert.equal(p.showPayload({ category: "", subcategory: "Food" }, cats).subcategory, "");
const off = p.showPayload({ explicit: "no" }, cats);
assert.equal(off.explicit, false);
assert.equal(off.locked, false);

assert.equal(p.feedsSummary({ active: 212, shared: 0 }), "212 live links");
assert.equal(p.feedsSummary({ active: 212, shared: 1 }), "212 live links · 1 look shared (more than 6 apps on one link)");
assert.equal(p.feedsSummary({ active: 212, shared: 3 }), "212 live links · 3 look shared (more than 6 apps on one link)");
assert.equal(p.feedsSummary({}), "0 live links");
assert.equal(p.feedsSummary(undefined), "0 live links");
assert.equal(p.appsLine(9), "9 apps this week");
assert.equal(p.appsLine(1), "1 app this week");
assert.equal(p.appsLine(0), "0 apps this week");
assert.equal(p.appsLine(undefined), "0 apps this week");
assert.equal(p.setupNotice({ site_address_missing: true }), "Set your site address so feeds and sign-in emails carry full links");
assert.equal(p.setupNotice({ site_address_missing: false }), "");
assert.equal(p.setupNotice(undefined), "");
console.log("podcast_test: ok");
