// Run with: node ui/readers_test.js
"use strict";
const assert = require("node:assert/strict");
const { whoLabel, READER_STRINGS } = require("./readers.js");

assert.ok(whoLabel("u1", "u1").includes("you"));
assert.equal(whoLabel("u2", "u1"), "u2");

const banned = ["b" + "rief", "prompt.md", "Goland" + "Projects"];
for (const v of Object.values(READER_STRINGS)) {
  for (const b of banned) assert.ok(!v.toLowerCase().includes(b.toLowerCase()), `${v} has ${b}`);
}
console.log("readers_test ok");
