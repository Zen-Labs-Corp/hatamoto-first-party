// Run with: node ui/competitions_test.js
"use strict";
const assert = require("node:assert/strict");

const { moveBreaker, pointsValid } = require("./competitions.js");

const list = ["difference", "scored", "head_to_head", "wins"];
assert.deepEqual(moveBreaker(list, 1, -1), ["scored", "difference", "head_to_head", "wins"]);
assert.deepEqual(moveBreaker(list, 1, 1), ["difference", "head_to_head", "scored", "wins"]);
assert.deepEqual(moveBreaker(list, 0, -1), list);
assert.deepEqual(moveBreaker(list, 3, 1), list);
assert.deepEqual(list, ["difference", "scored", "head_to_head", "wins"], "input is not changed");

assert.equal(pointsValid({ win: 3, draw: 1, loss: 0, forfeit: 0 }), true);
assert.equal(pointsValid({ win: 99, draw: -99, loss: 0, forfeit: 0 }), true);
assert.equal(pointsValid({ win: 100, draw: 1, loss: 0, forfeit: 0 }), false);
assert.equal(pointsValid({ win: 3, draw: 1.5, loss: 0, forfeit: 0 }), false);
assert.equal(pointsValid({ win: NaN, draw: 1, loss: 0, forfeit: 0 }), false);
assert.equal(pointsValid({ win: 3, draw: 1, loss: 0 }), false);
console.log("ok");
