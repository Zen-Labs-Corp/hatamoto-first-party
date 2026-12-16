// Run with: node jstest/map_test.js
// Loads assets/map.js under node, where document is undefined; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const path = require("node:path");

const { parseGeo, parsePoints } = require(path.join(__dirname, "..", "assets", "map.js"));

assert.deepEqual(parseGeo("52.5,-1.9,0"), { lat: 52.5, lng: -1.9, r: 0 });
assert.deepEqual(parseGeo("52.5,-1.9,800"), { lat: 52.5, lng: -1.9, r: 800 });
assert.deepEqual(parseGeo("52.5,-1.9"), { lat: 52.5, lng: -1.9, r: 0 });
for (const bad of ["", "x,y,z", "91,0,0", "0,181,0", "-91,0", "1", "1,2,3,4", "1,2,-5", ",,", "Infinity,0,0", null, undefined]) {
  assert.equal(parseGeo(bad), null, String(bad));
}

assert.deepEqual(parsePoints('[[52.5,-1.9,0,"1 bed","/a/b"]]'), [{ lat: 52.5, lng: -1.9, r: 0, label: "1 bed", href: "/a/b" }]);
const mixed = parsePoints(JSON.stringify([
  [1, 2, 0, "ok", "/ok"],
  [95, 2, 0, "lat", "/x"],
  ["a", 2, 0, "nan", "/x"],
  "junk",
  [1, 2, 0, "evil", "//evil.example"],
  [1, 2, 0, "js", "javascript:alert(1)"],
  [1, 2, -1, "neg", "/x"],
]));
assert.equal(mixed.length, 3);
assert.equal(mixed[0].href, "/ok");
assert.equal(mixed[1].label, "evil");
assert.equal(mixed[1].href, "");
assert.equal(mixed[2].href, "");
assert.deepEqual(parsePoints("not json"), []);
assert.deepEqual(parsePoints('{"a":1}'), []);

const many = JSON.stringify(Array.from({ length: 400 }, (_, i) => [1, 2, 0, "p" + i, "/p"]));
assert.equal(parsePoints(many).length, 300);

console.log("map_test ok");
