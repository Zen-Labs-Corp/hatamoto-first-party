// Run with: node ui/directory_test.js
// Loads ui/directory.js without a DOM and checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const d = require("./directory.js");

assert.equal(d.rowLabel({ state: "pending" }), "New listing");
assert.equal(d.rowLabel({ state: "listed", changed: true }), "Changed");
assert.equal(d.rowLabel({ state: "listed", changed: false }), "");
assert.equal(d.rowLabel({ state: "declined" }), "Declined");

assert.equal(d.viewLabel("waiting", 3), "Waiting (3)");
assert.equal(d.viewLabel("waiting", 0), "Waiting");
assert.equal(d.viewLabel("listed", 3), "Listed");

assert.deepEqual(d.actionsFor({ state: "pending" }), ["approve", "decline"]);
assert.deepEqual(d.actionsFor({ state: "listed", changed: true }), ["seen", "hide"]);
assert.deepEqual(d.actionsFor({ state: "listed" }), ["hide"]);
assert.deepEqual(d.actionsFor({ state: "hidden" }), ["unhide"]);
assert.deepEqual(d.actionsFor({ state: "declined" }), []);

assert.equal(d.shownTo({ visibility: "members" }), "Members");
assert.equal(d.shownTo({ visibility: "public" }), "Everyone");
console.log("directory_test ok");
