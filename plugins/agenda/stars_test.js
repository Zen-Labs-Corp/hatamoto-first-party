// Runs assets/plugin.js against a minimal DOM stub. No dependencies:
//   node stars_test.js
// Lives outside assets/ because everything under assets/ is served publicly.
'use strict';
var assert = require('assert');
var fs = require('fs');
var path = require('path');

var srcPath = path.join(__dirname, 'assets', 'plugin.js');
var src = fs.readFileSync(srcPath, 'utf8');
var p = require(srcPath);
var failures = 0;

function test(name, fn) {
  try { fn(); console.log('ok   ' + name); } catch (e) { failures++; console.log('FAIL ' + name + ': ' + e.message); }
}

var A = '0123456789abcdef0123456789abcdef';
var B = '11111111111111111111111111111111';
var C = '22222222222222222222222222222222';
var GONE = '33333333333333333333333333333333';

// ---- DOM stub: attribute-presence selectors only, as the script uses ----
function el(attrs, kids) {
  var listeners = {};
  var e = {
    attrs: attrs || {}, children: kids || [], hidden: false, _text: '',
    getAttribute: function (k) { return k in this.attrs ? this.attrs[k] : null; },
    setAttribute: function (k, v) { this.attrs[k] = String(v); },
    addEventListener: function (n, f) { (listeners[n] = listeners[n] || []).push(f); },
    focus: function () { if (this.doc) this.doc.activeElement = this; },
    click: function () { (listeners.click || []).forEach(function (f) { f({}); }); },
    listenerCount: function () { return Object.keys(listeners).reduce(function (n, k) { return n + listeners[k].length; }, 0); },
    querySelectorAll: function (sel) {
      var names = sel.split(',').map(function (s) { return s.replace(/^\[|\]$/g, ''); });
      var out = [];
      (function walk(n) {
        n.children.forEach(function (c) {
          if (names.some(function (nm) { return nm in c.attrs; })) out.push(c);
          walk(c);
        });
      })(this);
      return out;
    },
    querySelector: function (sel) { return this.querySelectorAll(sel)[0] || null; }
  };
  Object.defineProperty(e, 'textContent', { get: function () { return e._text; }, set: function (v) { e._text = String(v); } });
  Object.defineProperty(e, 'innerHTML', { set: function () { throw new Error('innerHTML used'); } });
  return e;
}

function storage(opts) {
  opts = opts || {};
  var data = {};
  return {
    data: data, reads: 0, writes: 0,
    getItem: function (k) { this.reads++; return k in data ? data[k] : null; },
    setItem: function (k, v) { this.writes++; if (opts.full && k.indexOf('__test') < 0) throw new Error('quota'); data[k] = String(v); },
    removeItem: function (k) { delete data[k]; }
  };
}

function win(st, throwing) {
  var w = { handlers: {}, addEventListener: function (n, f) { (w.handlers[n] = w.handlers[n] || []).push(f); },
    fire: function (n, e) { (w.handlers[n] || []).forEach(function (f) { f(e || {}); }); } };
  Object.defineProperty(w, 'localStorage', { get: function () { w.touched = (w.touched || 0) + 1; if (throwing) throw new Error('denied'); return st; } });
  return w;
}

function star(id) { return el({ 'data-agenda-star': id, 'aria-pressed': 'false' }, [el({ 'aria-hidden': 'true' })]); }
function page(kids) { return el({}, kids); }

function mineItem(id, day, start, end) {
  var s = star(id); s.hidden = true;
  var clash = el({ 'data-agenda-clash': '' }); clash.hidden = true;
  var li = el({ 'data-agenda-item': id, 'data-day': day, 'data-start': String(start), 'data-end': String(end) }, [s, clash]);
  li.hidden = true;
  return li;
}

function minePage(complete, items) {
  var days = {};
  items.forEach(function (it) { (days[it.attrs['data-day']] = days[it.attrs['data-day']] || []).push(it); });
  var dayEls = Object.keys(days).map(function (d) { return el({ 'data-agenda-day': '' }, [el({}, days[d])]); });
  var nojs = el({ 'data-agenda-nojs': '' });
  var list = el({ 'data-agenda-mine-list': '' }, dayEls); list.hidden = true;
  var empty = el({ 'data-agenda-mine-empty': '' }); empty.hidden = true;
  var link = el({ 'data-agenda-ics': '', href: '/p/agenda/mine.ics' });
  var ics = el({ 'data-agenda-mine-ics': '' }, [link]); ics.hidden = true;
  var root = el({ 'data-agenda-mine': '', 'data-agenda-complete': complete }, [nojs, empty, list, ics]);
  return { root: root, nojs: nojs, list: list, empty: empty, ics: ics, link: link, dayEls: dayEls };
}

function doc(kids) {
  var root = page(kids);
  return { activeElement: null, querySelector: root.querySelector.bind(root), querySelectorAll: root.querySelectorAll.bind(root) };
}

var KEY = 'hm-agenda:stars:';

// ---- pure helpers ----
test('normId', function () {
  assert.strictEqual(p.normId('01234567-89AB-cdef-0123-456789abcdef'), A);
  assert.strictEqual(p.normId(A.toUpperCase()), A);
  assert.strictEqual(p.normId('abc'), '');
  assert.strictEqual(p.normId(null), '');
  assert.strictEqual(p.normId(A + 'a'), '');
});

test('readStars is defensive', function () {
  var st = storage();
  assert.deepStrictEqual(p.readStars(st, KEY), []);
  st.data[KEY] = '{oops';
  assert.deepStrictEqual(p.readStars(st, KEY), []);
  st.data[KEY] = '{"a":1}';
  assert.deepStrictEqual(p.readStars(st, KEY), []);
  st.data[KEY] = JSON.stringify([A, A.toUpperCase(), 'zz', 5, B]);
  assert.deepStrictEqual(p.readStars(st, KEY), [A, B]);
  var many = [];
  for (var i = 0; i < 70; i++) many.push(('0000000000000000000000000000000' + i.toString(16)).slice(-32));
  st.data[KEY] = JSON.stringify(many);
  assert.strictEqual(p.readStars(st, KEY).length, 60);
});

test('overlaps is half open and per day', function () {
  var a = { day: 'd1', start: 600, end: 660 };
  assert.strictEqual(p.overlaps(a, { day: 'd1', start: 660, end: 720 }), false);
  assert.strictEqual(p.overlaps(a, { day: 'd1', start: 540, end: 600 }), false);
  assert.strictEqual(p.overlaps(a, { day: 'd2', start: 600, end: 660 }), false);
  assert.strictEqual(p.overlaps(a, { day: 'd1', start: 630, end: 690 }), true);
  assert.strictEqual(p.overlaps(a, { day: 'd1', start: 610, end: 620 }), true);
});

test('clashes picks the earliest other start', function () {
  var out = p.clashes([
    { id: 'x', day: 'd', start: 600, end: 720 },
    { id: 'y', day: 'd', start: 630, end: 660 },
    { id: 'z', day: 'd', start: 610, end: 640 },
    { id: 'w', day: 'd', start: 720, end: 780 }
  ]);
  assert.strictEqual(out.x, 610);
  assert.strictEqual(out.y, 600);
  assert.strictEqual(out.z, 600);
  assert.ok(!('w' in out));
});

test('basePath, hhmm, icsHref', function () {
  assert.strictEqual(p.basePath('/p/agenda/assets/plugin.js'), '');
  assert.strictEqual(p.basePath('/site/p/agenda/assets/plugin.js'), '/site');
  assert.strictEqual(p.basePath('https://example.org/site/p/agenda/assets/plugin.js?v=1'), '/site');
  assert.strictEqual(p.basePath(''), '');
  assert.strictEqual(p.basePath('/other/plugin.js'), '');
  assert.strictEqual(p.hhmm(570), '09:30');
  assert.strictEqual(p.hhmm(0), '00:00');
  assert.strictEqual(p.icsHref('/site', [A, B]), '/site/p/agenda/mine.ics?ids=' + A + ',' + B);
});

// ---- run ----
test('a page without markers touches no storage and binds nothing', function () {
  var st = storage(); var w = win(st);
  p.run(w, doc([el({ id: 'x' }), el({})]), '/p/agenda/assets/plugin.js');
  assert.ok(!w.touched);
  assert.strictEqual(st.reads + st.writes, 0);
});

test('blocked storage: no throw, buttons stay hidden', function () {
  var b = star(A); b.hidden = true;
  var c = el({ 'data-agenda-count': '' }); c._text = 'keep';
  p.run(win(null, true), doc([b, c]), '');
  assert.strictEqual(b.hidden, true);
  assert.strictEqual(b.listenerCount(), 0);
  assert.strictEqual(c.textContent, 'keep');
});

test('a full quota does not throw', function () {
  var b = star(A); b.hidden = true;
  var count = el({ 'data-agenda-count': '' });
  var st = storage({ full: true });
  p.run(win(st), doc([b, count]), '');
  b.click();
  assert.strictEqual(b.getAttribute('aria-pressed'), 'true');
  assert.strictEqual(count.textContent, '1');
});

test('starring updates storage, every button with the id, and the count', function () {
  var b1 = star(A.toUpperCase()); b1.hidden = true;
  var b2 = star('01234567-89ab-cdef-0123-456789abcdef'); b2.hidden = true;
  var other = star(B); other.hidden = true;
  var count = el({ 'data-agenda-count': '' });
  var st = storage();
  p.run(win(st), doc([b1, b2, other, count]), '/p/agenda/assets/plugin.js');
  assert.strictEqual(b1.hidden, false);
  assert.strictEqual(count.textContent, '');
  assert.strictEqual(b1.children[0].textContent, '\u2606');
  b1.click();
  assert.deepStrictEqual(JSON.parse(st.data[KEY]), [A]);
  assert.strictEqual(b1.getAttribute('aria-pressed'), 'true');
  assert.strictEqual(b2.getAttribute('aria-pressed'), 'true');
  assert.strictEqual(b2.children[0].textContent, '\u2605');
  assert.strictEqual(other.getAttribute('aria-pressed'), 'false');
  assert.strictEqual(count.textContent, '1');
  b2.click();
  assert.deepStrictEqual(JSON.parse(st.data[KEY]), []);
  assert.strictEqual(count.textContent, '');
  assert.strictEqual(b1.listenerCount(), 1);
});

test('stars survive a reload and live under the site path key', function () {
  var st = storage();
  var b = star(A); p.run(win(st), doc([b]), '/site/p/agenda/assets/plugin.js'); b.click();
  assert.ok(('hm-agenda:stars:/site') in st.data);
  var b2 = star(A); var count = el({ 'data-agenda-count': '' });
  p.run(win(st), doc([b2, count]), '/site/p/agenda/assets/plugin.js');
  assert.strictEqual(b2.getAttribute('aria-pressed'), 'true');
  assert.strictEqual(count.textContent, '1');
});

test('the 61st star is a no-op', function () {
  var st = storage(); var ids = [];
  for (var i = 0; i < 60; i++) ids.push(('0000000000000000000000000000000' + i.toString(16)).slice(-32));
  st.data[KEY] = JSON.stringify(ids);
  var b = star(A);
  p.run(win(st), doc([b]), '');
  b.click();
  assert.strictEqual(b.getAttribute('aria-pressed'), 'false');
  assert.strictEqual(JSON.parse(st.data[KEY]).length, 60);
});

test('my agenda: only starred items, clash text, empty day hidden, ics link', function () {
  var m = minePage('true', [
    mineItem(A, 'd1', 570, 630), mineItem(B, 'd1', 630, 690), mineItem(C, 'd1', 600, 660), mineItem(GONE, 'd2', 600, 660)
  ]);
  var st = storage(); st.data[KEY] = JSON.stringify([A, C, B]);
  var count = el({ 'data-agenda-count': '' });
  p.run(win(st), doc([m.root, count]), '');
  var items = m.root.querySelectorAll('[data-agenda-item]');
  assert.deepStrictEqual(items.map(function (i) { return i.hidden; }), [false, false, false, true]);
  assert.strictEqual(m.dayEls[0].hidden, false);
  assert.strictEqual(m.dayEls[1].hidden, true);
  assert.strictEqual(m.nojs.hidden, true);
  assert.strictEqual(m.list.hidden, false);
  assert.strictEqual(m.empty.hidden, true);
  assert.strictEqual(m.ics.hidden, false);
  assert.strictEqual(m.link.getAttribute('href'), '/p/agenda/mine.ics?ids=' + A + ',' + C + ',' + B);
  var note = function (i) { return items[i].querySelector('[data-agenda-clash]'); };
  assert.strictEqual(note(0).textContent, 'Clashes with a starred talk at 10:00'); // A 9:30-10:30 vs C 10:00
  assert.strictEqual(note(0).hidden, false);
  assert.strictEqual(note(2).textContent, 'Clashes with a starred talk at 09:30');
  assert.strictEqual(count.textContent, '3');
  // unstar C: its item goes, the clash of A goes with it
  items[2].querySelector('[data-agenda-star]').click();
  assert.strictEqual(items[2].hidden, true);
  assert.strictEqual(note(0).hidden, true);
  assert.strictEqual(note(0).textContent, '');
  assert.strictEqual(count.textContent, '2');
});

test('my agenda: the clash text for items that only touch is absent', function () {
  var m = minePage('true', [mineItem(A, 'd1', 600, 660), mineItem(B, 'd1', 660, 720)]);
  var st = storage(); st.data[KEY] = JSON.stringify([A, B]);
  p.run(win(st), doc([m.root]), '');
  m.root.querySelectorAll('[data-agenda-clash]').forEach(function (n) { assert.strictEqual(n.hidden, true); });
});

test('my agenda: 10:30 clash text', function () {
  var m = minePage('true', [mineItem(A, 'd1', 570, 615), mineItem(B, 'd1', 630, 660), mineItem(C, 'd1', 600, 640)]);
  var st = storage(); st.data[KEY] = JSON.stringify([B, C]);
  p.run(win(st), doc([m.root]), '');
  var n = m.root.querySelectorAll('[data-agenda-item]')[1].querySelector('[data-agenda-clash]');
  assert.strictEqual(n.textContent, 'Clashes with a starred talk at 10:00');
  var n2 = m.root.querySelectorAll('[data-agenda-item]')[2].querySelector('[data-agenda-clash]');
  assert.strictEqual(n2.textContent, 'Clashes with a starred talk at 10:30');
});

test('my agenda: stale ids dropped only on a complete page', function () {
  var st = storage(); st.data[KEY] = JSON.stringify([A, GONE]);
  p.run(win(st), doc([minePage('true', [mineItem(A, 'd1', 600, 660)]).root]), '');
  assert.deepStrictEqual(JSON.parse(st.data[KEY]), [A]);
  var st2 = storage(); st2.data[KEY] = JSON.stringify([A, GONE]);
  p.run(win(st2), doc([minePage('false', [mineItem(A, 'd1', 600, 660)]).root]), '');
  assert.deepStrictEqual(JSON.parse(st2.data[KEY]), [A, GONE]);
});

test('my agenda: no stars shows the empty text and hides the calendar link', function () {
  var m = minePage('true', [mineItem(A, 'd1', 600, 660)]);
  p.run(win(storage()), doc([m.root]), '');
  assert.strictEqual(m.empty.hidden, false);
  assert.strictEqual(m.ics.hidden, true);
  assert.strictEqual(m.dayEls[0].hidden, true);
  assert.strictEqual(m.nojs.hidden, true);
});

test('the source makes no request, sets no cookie and writes no markup', function () {
  ['fetch(', 'XMLHttpRequest', 'sendBeacon', 'WebSocket', 'new Image', 'document.cookie', 'innerHTML', 'insertAdjacentHTML'].forEach(function (bad) {
    assert.ok(src.indexOf(bad) < 0, 'plugin.js contains ' + bad);
  });
});

test('stars from two tabs on one storage are both kept', function () {
  var st = storage();
  var a1 = star(A), b1 = star(B), a2 = star(A), b2 = star(B);
  var w1 = win(st), w2 = win(st);
  var c2 = el({ 'data-agenda-count': '' });
  p.run(w1, doc([a1, b1]), ''); p.run(w2, doc([a2, b2, c2]), '');
  a1.click();
  b2.click();
  assert.deepStrictEqual(JSON.parse(st.data[KEY]), [A, B]);
  assert.strictEqual(c2.textContent, '2');
  assert.strictEqual(a2.getAttribute('aria-pressed'), 'true');
});

test('a storage event or pageshow repaints from storage', function () {
  var st = storage();
  var b = star(A); var count = el({ 'data-agenda-count': '' });
  var w = win(st);
  p.run(w, doc([b, count]), '');
  st.data[KEY] = JSON.stringify([A]);
  w.fire('storage', { key: 'other' });
  assert.strictEqual(b.getAttribute('aria-pressed'), 'false');
  w.fire('storage', { key: KEY });
  assert.strictEqual(b.getAttribute('aria-pressed'), 'true');
  assert.strictEqual(count.textContent, '1');
  st.data[KEY] = '[]';
  w.fire('pageshow', {});
  assert.strictEqual(b.getAttribute('aria-pressed'), 'false');
  assert.strictEqual(count.textContent, '');
});

test('my agenda: a complete page that lists nothing keeps the stars', function () {
  var st = storage(); st.data[KEY] = JSON.stringify([A, GONE]);
  p.run(win(st), doc([minePage('true', []).root]), '');
  assert.deepStrictEqual(JSON.parse(st.data[KEY]), [A, GONE]);
  assert.strictEqual(st.writes, 1); // the storage probe only, no write of the stars
});

test('my agenda: unstarring moves focus to the next item, the previous, then the empty text', function () {
  var m = minePage('true', [mineItem(A, 'd1', 540, 600), mineItem(B, 'd1', 600, 660), mineItem(C, 'd1', 660, 720)]);
  var d = doc([m.root]);
  var st = storage(); st.data[KEY] = JSON.stringify([A, B, C]);
  p.run(win(st), d, '');
  var items = m.root.querySelectorAll('[data-agenda-item]');
  var btn = function (i) { return items[i].querySelector('[data-agenda-star]'); };
  items.forEach(function (i) { i.doc = d; i.querySelector('[data-agenda-star]').doc = d; });
  m.empty.doc = d;
  d.activeElement = btn(1); btn(1).click();
  assert.strictEqual(d.activeElement, btn(2));
  d.activeElement = btn(2); btn(2).click();
  assert.strictEqual(d.activeElement, btn(0));
  d.activeElement = btn(0); btn(0).click();
  assert.strictEqual(d.activeElement, m.empty);
  assert.strictEqual(m.empty.hidden, false);
  assert.strictEqual(m.empty.getAttribute('tabindex'), '-1');
});

if (failures) { console.log(failures + ' failed'); process.exitCode = 1; } else console.log('all ok');
