// Run with: node ui/tables_test.js
"use strict";
const assert = require("node:assert/strict");

const { parsePasted, manualBody, gdLabel } = require("./tables.js");

assert.equal(gdLabel(14), "+14");
assert.equal(gdLabel(0), "0");
assert.equal(gdLabel(-3), "-3");

const row = { position: 1, team: "Home FC", played: 10, won: 7, drawn: 2, lost: 1, goals_for: 21, goals_against: 7, points: 23 };
assert.deepEqual(parsePasted("1\tHome FC\t10\t7\t2\t1\t21\t7\t23"), [row]);
assert.deepEqual(parsePasted("1, Home FC, 10, 7, 2, 1, 21, 7, 23\n"), [row]);
// a line without the position column is numbered by its order
assert.deepEqual(parsePasted("Away Town,10,5,2,3,15,12,17"), [{ ...row, position: 1, team: "Away Town", won: 5, drawn: 2, lost: 3, goals_for: 15, goals_against: 12, points: 17 }]);
// header line skipped, blank lines ignored
const pasted = parsePasted("Pos,Team,P,W,D,L,F,A,Pts\n\n1,Home FC,10,7,2,1,21,7,23\n2,Away Town,10,5,2,3,15,12,17");
assert.equal(pasted.length, 2);
assert.equal(pasted[1].team, "Away Town");
// a negative points value (deduction applied) is a number
assert.equal(parsePasted("3,Side,10,1,1,8,5,20,-2")[0].points, -2);
// errors name the line
assert.deepEqual(parsePasted("1,Home FC,10,7,2,1,21,7,23\n2,Away Town,10,x,2,3,15,12,17"), { error: "Line 2: a number is not a number." });
assert.deepEqual(parsePasted("1,Home FC,10,7"), { error: "Line 1: expected 8 or 9 columns." });
assert.deepEqual(parsePasted("1,,10,7,2,1,21,7,23"), { error: "Line 1: the team name is empty." });
assert.ok(parsePasted(Array.from({ length: 41 }, (_, i) => `${i + 1},T${i},0,0,0,0,0,0,0`).join("\n")).error);
assert.deepEqual(parsePasted(""), []);

assert.deepEqual(manualBody(3, "2026-12-12", [row]), { division_id: 3, updated_on: "2026-12-12", rows: [row] });
assert.deepEqual(manualBody(3, "", []), { division_id: 3, updated_on: "", rows: [] });
console.log("ok");
