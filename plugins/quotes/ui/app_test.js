// Run with: node ui/app_test.js
// Loads ui/app.js with a minimal fake DOM and checks photoLine.
"use strict";
const assert = require("node:assert/strict");

class Node {
  constructor(tag) { this.tag = tag; this.children = []; }
  append(...kids) { this.children.push(...kids); }
  addEventListener() {}
  replaceChildren() {}
  classList = { toggle() {} };
}
global.document = { createElement: (tag) => new Node(tag), querySelector: () => new Node("div") };
global.hatamoto = { ready: new Promise(() => {}) };
const { photoLine } = require("./app.js");

// No photos: no "Photos: 0" line.
assert.equal(photoLine({ photo_count: 0, form_slug: "quote-request" }), null);
assert.equal(photoLine({ form_slug: "quote-request" }), null);
// Photos but no admin link on this host: the plain note.
assert.equal(photoLine({ photo_count: 2, submission_id: "s1", form_slug: "quote-request" }).textContent, "Photos: 2 (Forms > quote-request)");
