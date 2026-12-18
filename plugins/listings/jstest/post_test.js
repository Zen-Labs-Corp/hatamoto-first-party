// Run with: node jstest/post_test.js
// Loads assets/post.js under node, where document is undefined; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const path = require("node:path");

const { upgrade } = require(path.join(__dirname, "..", "assets", "post.js"));

// A tiny document: elements are plain objects, replaceWith swaps them in a list.
function fakeDoc(inputs) {
  const nodes = inputs.slice();
  for (const n of nodes) {
    n.replaceWith = (el) => { nodes[nodes.indexOf(n)] = el; };
    n.getAttribute = (k) => (k in n.attrs ? n.attrs[k] : null);
  }
  return {
    nodes,
    createElement: (tag) => ({ tag }),
    querySelectorAll: (sel) => {
      assert.equal(sel, "input[data-lst-textarea]");
      return nodes.filter((n) => n.tag === "input" && "data-lst-textarea" in n.attrs);
    },
  };
}

const marked = { tag: "input", name: "f_body", value: "a", maxLength: 5000, attrs: { "data-lst-textarea": "1", "data-lst-value": "a\n\nb" } };
const plain = { tag: "input", name: "name", value: "x", maxLength: 120, attrs: {} };
const doc = fakeDoc([plain, marked]);
upgrade(doc);
assert.equal(doc.nodes[0], plain, "an unmarked input is untouched");
const ta = doc.nodes[1];
assert.equal(ta.tag, "textarea");
assert.equal(ta.name, "f_body");
assert.equal(ta.maxLength, 5000);
assert.equal(ta.rows, 8);
assert.equal(ta.value, "a\n\nb");

// Without the attribute value the input's own value is kept; no maxlength sets none.
const bare = { tag: "input", name: "f_x", value: "kept", maxLength: -1, attrs: { "data-lst-textarea": "1" } };
const doc2 = fakeDoc([bare]);
upgrade(doc2);
assert.equal(doc2.nodes[0].value, "kept");
assert.equal(doc2.nodes[0].maxLength, undefined);
console.log("post_test ok");
