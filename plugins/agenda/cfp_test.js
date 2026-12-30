// Runs the call-for-proposals draft code of assets/plugin.js against a minimal
// DOM stub. No dependencies:
//   node cfp_test.js
// Lives outside assets/ because everything under assets/ is served publicly.
'use strict';
var assert = require('assert');
var path = require('path');

var p = require(path.join(__dirname, 'assets', 'plugin.js'));
var failures = 0;

function test(name, fn) {
  try { fn(); console.log('ok   ' + name); } catch (e) { failures++; console.log('FAIL ' + name + ': ' + e.message); }
}

// field is a form control stub.
function field(name, type, value, attrs) {
  return { name: name, type: type, value: value, attrs: attrs || {}, focused: false,
    focus: function () { this.focused = true; } };
}

// form is a form stub with the controls p.cfpDraft reads and writes.
function form(action, fields) {
  var listeners = {};
  return {
    action: action, elements: fields, listeners: listeners,
    getAttribute: function (k) { return k === 'action' ? action : null; },
    addEventListener: function (n, f) { (listeners[n] = listeners[n] || []).push(f); },
    submit: function () { (listeners.submit || []).forEach(function (f) { f({}); }); },
    querySelectorAll: function (sel) {
      if (sel !== 'input[data-rows]') throw new Error('unexpected selector ' + sel);
      return fields.filter(function (f) { return f.type === 'text' && f.rows; });
    },
    querySelector: function (sel) {
      if (sel !== '[aria-invalid="true"]') throw new Error('unexpected selector ' + sel);
      for (var i = 0; i < fields.length; i++) if (fields[i].attrs['aria-invalid'] === 'true') return fields[i];
      return null;
    }
  };
}

function newFields() {
  return [
    field('ft', 'hidden', 'signed-token'), field('website', 'text', ''), field('token', 'hidden', 'edit-token'),
    field('title', 'text', ''), field('abstract', 'text', ''), field('format', 'select-one', 'Talk'),
    field('email', 'email', ''), field('consent', 'checkbox', '1')
  ];
}

function byName(fields, name) { return fields.filter(function (f) { return f.name === name; })[0]; }

// longInput is a one-line input the page marks for a text area.
// Like a real text input, .value drops line breaks; the attribute keeps them.
// data is the page's data-value attribute, when it carries one.
function longInput(name, rows, value, data) {
  var attrs = { id: 'cfp-' + name, name: name, maxlength: '3000', 'aria-describedby': name + '-hint', 'data-rows': String(rows), value: value };
  if (data !== undefined) attrs['data-value'] = data;
  var f = field(name, 'text', '', attrs);
  var current = value.replace(/[\r\n]/g, '');
  Object.defineProperty(f, 'value', { get: function () { return current; }, set: function (v) { current = String(v).replace(/[\r\n]/g, ''); } });
  f.rows = rows;
  f.required = name === 'abstract';
  f.getAttribute = function (k) { return k in this.attrs ? this.attrs[k] : null; };
  f.replaceWith = function (n) { this.replacedBy = n; };
  return f;
}

// page is a document stub holding the forms and an optional alert.
function page(forms, alert) {
  return {
    querySelectorAll: function (sel) { if (sel !== 'form.cfp-form') throw new Error('unexpected selector ' + sel); return forms; },
    getElementById: function (id) { return id === 'cfp-alert' ? alert || null : null; },
    createElement: function (tag) {
      return { tag: tag, attrs: {}, value: '', focused: false, focus: function () { this.focused = true; }, setAttribute: function (k, v) { this.attrs[k] = String(v); } };
    }
  };
}

function storage() {
  var data = {};
  return { data: data, getItem: function (k) { return k in data ? data[k] : null; },
    setItem: function (k, v) { data[k] = String(v); }, removeItem: function (k) { delete data[k]; } };
}

function win(st, search) { return { sessionStorage: st, location: { search: search || '' } }; }

var DRAFT = 'hm-agenda:cfp-draft';

function typeAndSubmit(st, fields) {
  byName(fields, 'title').value = 'My talk';
  byName(fields, 'abstract').value = 'About it';
  byName(fields, 'email').value = 'ada@example.org';
  byName(fields, 'website').value = 'bot';
  var f = form('/p/agenda/cfp', fields);
  p.cfpDraft(win(st), page([f]));
  f.submit();
}

test('submit keeps the typed values and nothing secret', function () {
  var st = storage();
  typeAndSubmit(st, newFields());
  var saved = JSON.parse(st.data[DRAFT]);
  assert.deepStrictEqual(saved.values, { title: 'My talk', abstract: 'About it', format: 'Talk', email: 'ada@example.org' });
  ['ft', 'website', 'token', 'consent'].forEach(function (k) { assert.ok(!(k in saved.values), k + ' was kept'); });
});

test('after an error the values come back and the first invalid field has focus', function () {
  var st = storage();
  typeAndSubmit(st, newFields());
  var fields = newFields();
  byName(fields, 'email').attrs['aria-invalid'] = 'true';
  var alert = { focus: function () { this.focused = true; } };
  p.cfpDraft(win(st, '?cfp=invalid&f=email'), page([form('/p/agenda/cfp', fields)], alert));
  assert.strictEqual(byName(fields, 'title').value, 'My talk');
  assert.strictEqual(byName(fields, 'email').value, 'ada@example.org');
  assert.strictEqual(byName(fields, 'website').value, '', 'honeypot restored');
  assert.strictEqual(byName(fields, 'consent').value, '1');
  assert.strictEqual(byName(fields, 'ft').value, 'signed-token');
  assert.strictEqual(byName(fields, 'email').focused, true);
  assert.ok(!alert.focused);
});

test('an error without an invalid field restores the values and focuses the alert', function () {
  var st = storage();
  typeAndSubmit(st, newFields());
  var fields = newFields();
  var alert = { focus: function () { this.focused = true; } };
  p.cfpDraft(win(st, '?cfp=early'), page([form('/p/agenda/cfp', fields)], alert));
  assert.strictEqual(byName(fields, 'abstract').value, 'About it');
  assert.strictEqual(alert.focused, true);
  fields.forEach(function (f) { assert.ok(!f.focused); });
});

test('without an alert nothing is restored or focused', function () {
  var st = storage();
  typeAndSubmit(st, newFields());
  var fields = newFields();
  p.cfpDraft(win(st), page([form('/p/agenda/cfp', fields)], null));
  assert.strictEqual(byName(fields, 'title').value, '');
});

test('a draft of another form is not restored', function () {
  var st = storage();
  typeAndSubmit(st, newFields());
  var fields = newFields();
  var alert = { focus: function () {} };
  p.cfpDraft(win(st, '?cfp=invalid'), page([form('/p/agenda/cfp/edit', fields)], alert));
  assert.strictEqual(byName(fields, 'title').value, '');
});

test('sent and saved clear the draft', function () {
  ['?cfp=sent', '?cfp=saved&token=x', '?x=1&cfp=sent'].forEach(function (search) {
    var st = storage();
    st.data[DRAFT] = '{"action":"/p/agenda/cfp","values":{"title":"x"}}';
    p.cfpDraft(win(st, search), page([form('/p/agenda/cfp', newFields())], null));
    assert.ok(!(DRAFT in st.data), search);
  });
});

test('the withdraw form is not the proposal form', function () {
  var st = storage();
  var withdraw = form('/p/agenda/cfp/withdraw', [field('ft', 'hidden', 'x')]);
  var edit = form('/p/agenda/cfp/edit', newFields());
  p.cfpDraft(win(st), page([withdraw, edit]));
  assert.strictEqual(withdraw.listeners.submit, undefined);
  assert.strictEqual(edit.listeners.submit.length, 1);
});

test('blocked storage does nothing and throws nothing', function () {
  var blocked = { sessionStorage: { setItem: function () { throw new Error('blocked'); }, removeItem: function () {} }, location: { search: '?cfp=invalid' } };
  var f = form('/p/agenda/cfp', newFields());
  p.cfpDraft(blocked, page([f], { focus: function () { throw new Error('focused'); } }));
  assert.strictEqual(f.listeners.submit, undefined);
  p.cfpDraft({ get sessionStorage() { throw new Error('denied'); } }, page([f]));
});

test('a page without the proposal form gets no listeners', function () {
  var st = storage();
  var d = page([]);
  p.cfpDraft(win(st), d);
  p.cfpDraft(win(st, '?cfp=invalid'), d);
  assert.deepStrictEqual(st.data, {});
});

test('long-text inputs become text areas that keep value, name and aria', function () {
  var abs = longInput('abstract', 8, 'Line one');
  var bio = longInput('bio', 4, '');
  var f = form('/p/agenda/cfp', [field('title', 'text', 'T'), abs, bio]);
  p.cfpDraft(win(storage()), page([f]));
  var ta = abs.replacedBy;
  assert.strictEqual(ta.tag, 'textarea');
  assert.strictEqual(ta.attrs.rows, '8');
  assert.strictEqual(ta.attrs.name, 'abstract');
  assert.strictEqual(ta.attrs.id, 'cfp-abstract');
  assert.strictEqual(ta.attrs.maxlength, '3000');
  assert.strictEqual(ta.attrs['aria-describedby'], 'abstract-hint');
  assert.strictEqual(ta.required, true);
  assert.strictEqual(ta.value, 'Line one');
  assert.strictEqual(bio.replacedBy.attrs.rows, '4');
  assert.ok(!bio.replacedBy.required);
});

test('a stored line break survives the upgrade to a text area', function () {
  var abs = longInput('abstract', 8, 'One.\nTwo.');
  p.cfpDraft(win(storage()), page([form('/p/agenda/cfp', [abs])]));
  assert.strictEqual(abs.replacedBy.value, 'One.\nTwo.');
});

test('the data-value attribute is preferred over the one-line text', function () {
  var abs = longInput('abstract', 8, 'One. Two.', 'One.\nTwo.');
  p.cfpDraft(win(storage()), page([form('/p/agenda/cfp', [abs])]));
  assert.strictEqual(abs.replacedBy.value, 'One.\nTwo.');
});

test('what the visitor already typed is kept', function () {
  var abs = longInput('abstract', 8, 'One.\nTwo.', 'One.\nTwo.');
  abs.value = 'typed already';
  p.cfpDraft(win(storage()), page([form('/p/agenda/cfp', [abs])]));
  assert.strictEqual(abs.replacedBy.value, 'typed already');
});

test('focus moves to the new text area when the visitor was typing in the field', function () {
  var abs = longInput('abstract', 8, 'x');
  var d = page([form('/p/agenda/cfp', [abs])]);
  d.activeElement = abs;
  p.cfpDraft(win(storage()), d);
  assert.strictEqual(abs.replacedBy.focused, true);
});

test('text areas are made even when storage is blocked', function () {
  var abs = longInput('abstract', 8, '');
  var blocked = { get sessionStorage() { throw new Error('denied'); } };
  p.cfpDraft(blocked, page([form('/p/agenda/cfp', [abs])]));
  assert.strictEqual(abs.replacedBy.tag, 'textarea');
});

if (failures) { console.log(failures + ' failed'); process.exitCode = 1; } else console.log('all ok');
