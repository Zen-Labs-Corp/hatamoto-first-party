// Runs assets/plugin.js against a minimal DOM stub. No dependencies:
//   node plugin_test.js
// Lives outside assets/ because everything under assets/ is served publicly.
'use strict';
var assert = require('assert');
var fs = require('fs');
var path = require('path');
var vm = require('vm');

var src = fs.readFileSync(path.join(__dirname, 'assets', 'plugin.js'), 'utf8');

// load runs the script with a stub document; has says which selectors exist.
function load(has) {
  var touched = [];
  var listeners = {};
  var hint = { hidden: true };
  var link = function (href) { return { getAttribute: function () { return href; } }; };
  var nav = { querySelector: function (sel) { return has.links && has.links[sel] ? link(has.links[sel]) : null; } };
  var figure = { addEventListener: function (n, f) { listeners[n] = f; } };
  var location = { href: '/g/x' };
  var document = {
    querySelector: function (sel) {
      touched.push(sel);
      if (sel === '.cg .cg-nav') return has.nav ? nav : null;
      if (sel === '.cg .cg-photo') return has.nav ? figure : null;
      if (sel === '.cg [data-cg-hint]') return has.nav ? hint : null;
      return null;
    },
    addEventListener: function (n, f) { listeners[n] = f; },
  };
  var module = { exports: {} };
  vm.runInNewContext(src, { document: document, window: { location: location }, module: module });
  return { exports: module.exports, touched: touched, listeners: listeners, hint: hint, location: location };
}

var pure = load({}).exports;
assert.strictEqual(pure.swipeDirection(80, 10), 'prev');
assert.strictEqual(pure.swipeDirection(-80, 10), 'next');
assert.strictEqual(pure.swipeDirection(40, 0), '');
assert.strictEqual(pure.swipeDirection(60, 70), '');
assert.strictEqual(pure.keyTarget('ArrowLeft'), 'prev');
assert.strictEqual(pure.keyTarget('ArrowRight'), 'next');
assert.strictEqual(pure.keyTarget('Escape'), 'back');
assert.strictEqual(pure.keyTarget('a'), '');
assert.strictEqual(pure.heartBody([['file', 'a b'], ['on', '1']]), 'file=a%20b&on=1');
assert.strictEqual(pure.heartBody([]), '');
assert.strictEqual(pure.heartBody([['set', 'x&y=z']]), 'set=x%26y%3Dz');

// Without .cg-nav the script touches nothing else.
var none = load({});
assert.deepStrictEqual(none.touched, ['.cg .cg-nav']);
assert.deepStrictEqual(Object.keys(none.listeners), ['submit']);

// With it: arrow keys follow the links, an input keeps its keys, the hint shows.
var page = load({ nav: true, links: { 'a[rel=prev]': '/g/x?photo=a', 'a[rel=next]': '/g/x?photo=c', 'a:not([rel])': '/g/x' } });
assert.strictEqual(page.hint.hidden, false);
page.listeners.keydown({ key: 'ArrowRight', target: { tagName: 'BODY' } });
assert.strictEqual(page.location.href, '/g/x?photo=c');
page.listeners.keydown({ key: 'ArrowLeft', target: { tagName: 'BODY' } });
assert.strictEqual(page.location.href, '/g/x?photo=a');
page.listeners.keydown({ key: 'Escape', target: { tagName: 'BODY' } });
assert.strictEqual(page.location.href, '/g/x');
page.location.href = 'unchanged';
page.listeners.keydown({ key: 'ArrowRight', target: { tagName: 'INPUT' } });
assert.strictEqual(page.location.href, 'unchanged');
page.listeners.touchstart({ changedTouches: [{ clientX: 200, clientY: 10 }] });
page.listeners.touchend({ changedTouches: [{ clientX: 100, clientY: 20 }] });
assert.strictEqual(page.location.href, '/g/x?photo=c');

// Other forms are left alone; a heart form is taken over.
var other = { prevented: false };
none.listeners.submit({ target: { classList: { contains: function () { return false; } } }, preventDefault: function () { other.prevented = true; } });
assert.strictEqual(other.prevented, false);

// After a swap every other heart form of the page follows the fetched document.
function heart(file) {
  return { file: file, replaced: null, querySelector: function () { return { value: file }; }, replaceWith: function (n) { this.replaced = n; } };
}
var here = [heart('a'), heart('b'), heart('z')];
pure.refreshHearts(here, [heart('a'), heart('b')], function (n) { return 'new-' + n.file; });
assert.deepStrictEqual(here.map(function (f) { return f.replaced; }), ['new-a', 'new-b', null]);

// focusHeart focuses the enabled heart of the matching file only.
var focused = null;
var focusArgs = null;
function focusForm(file, disabled) {
  var btn = { disabled: disabled, focus: function (o) { focused = this; focusArgs = o; } };
  var form = {
    btn: btn,
    querySelector: function (sel) { return sel === 'input[name=file]' ? { value: file } : sel === '.cg-heart' ? btn : null; },
  };
  return form;
}
var forms = [focusForm('a', false), focusForm('b', false), focusForm('c', true)];
assert.strictEqual(pure.focusHeart(forms, 'b'), true);
assert.strictEqual(focused, forms[1].btn);
assert.strictEqual(focusArgs.preventScroll, true);
focused = null;
assert.strictEqual(pure.focusHeart(forms, 'c'), false);
assert.strictEqual(pure.focusHeart(forms, 'zz'), false);
assert.strictEqual(focused, null);

console.log('ok');
