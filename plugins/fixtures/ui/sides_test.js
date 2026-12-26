// Run with: node ui/sides_test.js
"use strict";
const assert = require("node:assert/strict");

const { sideRow } = require("./sides.js");

const side = {
  id: 1, name: "Reds", division_id: 7, team: { id: "t1", slug: "reds", name: "Reds 1st" },
  venue: { id: "v1", slug: "park", name: "Park" }, manager_name: "Sam", manager_email: "sam@example.org",
};
const row = sideRow(side, { 7: "League · Division 1" });
assert.deepEqual(row, { name: "Reds", division: "League · Division 1", ours: "Reds 1st", venue: "Park", manager: "Sam" });
assert.ok(!JSON.stringify(row).includes("sam@example.org"), "the table never shows the email");

const bare = sideRow({ id: 2, name: "Blues", division_id: null, team: null, venue: null, manager_name: "", manager_email: "" });
assert.deepEqual(bare, { name: "Blues", division: "-", ours: "-", venue: "-", manager: "-" });
console.log("ok");
