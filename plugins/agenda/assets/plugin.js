// Stars for the agenda. Keeps the starred session ids in this browser only
// (localStorage), fills the star count and the personal agenda page. On the
// call for proposals it also keeps what was typed for one tab (sessionStorage)
// while a post that came back with an error is corrected. Nothing is sent
// anywhere and no cookie is set. Text is set with textContent and
// listeners with addEventListener only; nothing in here can throw out of the
// script, and a page without any of the markers is left alone.
(function () {
  'use strict';

  var MAX = 60;
  var PREFIX = 'hm-agenda:stars:';
  var ID = /^[0-9a-f]{32}$/;
  var MARKERS = '[data-agenda-star],[data-agenda-count],[data-agenda-mine]';

  // normId is the one id form everywhere: lower case, no dashes, 32 hex
  // characters; '' for anything else.
  function normId(s) {
    s = String(s || '').replace(/-/g, '').toLowerCase();
    return ID.test(s) ? s : '';
  }

  // basePath is the part of the script's own address before /p/agenda/, the
  // site path when the site is not at the root of its host.
  function basePath(src) {
    try {
      var m = /^(?:[a-z][a-z0-9+.\-]*:\/\/[^\/?#]*)?([^?#]*)/i.exec(String(src || ''));
      var i = m[1].indexOf('/p/agenda/');
      return i < 0 ? '' : m[1].slice(0, i);
    } catch (e) {
      return '';
    }
  }

  // storage answers the usable localStorage, or null when it is missing or blocked.
  function storage(win) {
    try {
      var s = win.localStorage;
      var k = PREFIX + '__test';
      s.setItem(k, '1');
      s.removeItem(k);
      return s;
    } catch (e) {
      return null;
    }
  }

  function readStars(st, key) {
    var out = [];
    try {
      var a = JSON.parse(st.getItem(key) || '[]');
      if (!Array.isArray(a)) return [];
      for (var i = 0; i < a.length && out.length < MAX; i++) {
        var id = normId(a[i]);
        if (id && out.indexOf(id) < 0) out.push(id);
      }
    } catch (e) {
      return [];
    }
    return out;
  }

  function writeStars(st, key, ids) {
    try { st.setItem(key, JSON.stringify(ids)); } catch (e) { /* quota or blocked: the stars last for this page */ }
  }

  // overlaps is the rule of the clash list: same day, half open, so
  // back-to-back sessions do not clash.
  function overlaps(a, b) {
    return a.day === b.day && a.start < b.end && b.start < a.end;
  }

  // clashes maps the id of each overlapping item to the earliest start (in
  // minutes) of another item it overlaps.
  function clashes(items) {
    var out = {};
    for (var i = 0; i < items.length; i++) {
      for (var j = 0; j < items.length; j++) {
        if (i === j || !overlaps(items[i], items[j])) continue;
        var id = items[i].id;
        if (!(id in out) || items[j].start < out[id]) out[id] = items[j].start;
      }
    }
    return out;
  }

  function pad(n) { return (n < 10 ? '0' : '') + n; }
  function hhmm(min) { return pad(Math.floor(min / 60)) + ':' + pad(min % 60); }

  function icsHref(base, ids) { return base + '/p/agenda/mine.ics?ids=' + ids.join(','); }

  function all(root, sel) { return Array.prototype.slice.call(root.querySelectorAll(sel)); }

  function readItems(root) {
    return all(root, '[data-agenda-item]').map(function (el) {
      return {
        el: el,
        id: normId(el.getAttribute('data-agenda-item')),
        day: el.getAttribute('data-day') || '',
        start: parseInt(el.getAttribute('data-start'), 10),
        end: parseInt(el.getAttribute('data-end'), 10)
      };
    });
  }

  function run(win, doc, scriptSrc) {
    try {
      if (!doc.querySelector(MARKERS)) return; // nothing of ours here: touch nothing
      var st = storage(win);
      if (!st) return; // blocked storage: stay in the no-JS state
      var base = basePath(scriptSrc);
      var key = PREFIX + base;
      var stars = readStars(st, key);

      var mine = doc.querySelector('[data-agenda-mine]');
      var items = mine ? readItems(mine) : [];
      if (mine && items.length > 0 && mine.getAttribute('data-agenda-complete') === 'true') {
        var known = items.map(function (it) { return it.id; });
        var kept = stars.filter(function (id) { return known.indexOf(id) >= 0; });
        if (kept.length !== stars.length) {
          stars = kept;
          writeStars(st, key, stars);
        }
      }

      var buttons = all(doc, '[data-agenda-star]');
      var counts = all(doc, '[data-agenda-count]');

      function paint() {
        buttons.forEach(function (b) {
          var on = stars.indexOf(normId(b.getAttribute('data-agenda-star'))) >= 0;
          b.setAttribute('aria-pressed', on ? 'true' : 'false');
          var glyph = b.querySelector('[aria-hidden]');
          if (glyph) glyph.textContent = on ? '\u2605' : '\u2606';
        });
        counts.forEach(function (c) { c.textContent = stars.length ? String(stars.length) : ''; });
        if (mine) paintMine();
      }

      function paintMine() {
        var shown = items.filter(function (it) { return stars.indexOf(it.id) >= 0; });
        var clash = clashes(shown);
        var next = nextFocus(shown);
        items.forEach(function (it) {
          var on = shown.indexOf(it) >= 0;
          it.el.hidden = !on;
          var note = it.el.querySelector('[data-agenda-clash]');
          if (note) {
            var hit = on && it.id in clash;
            note.textContent = hit ? 'Clashes with a starred talk at ' + hhmm(clash[it.id]) : '';
            note.hidden = !hit;
          }
        });
        all(mine, '[data-agenda-day]').forEach(function (day) {
          day.hidden = all(day, '[data-agenda-item]').every(function (el) { return el.hidden; });
        });
        setHidden(mine, '[data-agenda-nojs]', true);
        setHidden(mine, '[data-agenda-mine-list]', false);
        setHidden(mine, '[data-agenda-mine-empty]', shown.length > 0);
        setHidden(mine, '[data-agenda-mine-ics]', stars.length === 0);
        var link = mine.querySelector('[data-agenda-ics]');
        if (link) link.setAttribute('href', icsHref(base, stars));
        if (next) {
          var target = next.btn || mine.querySelector('[data-agenda-mine-empty]');
          if (target) {
            if (!next.btn) target.setAttribute('tabindex', '-1');
            if (target.focus) target.focus();
          }
        }
      }

      // nextFocus answers {btn} (the star button of the next, else the
      // previous, still starred item) when the focused star button belongs to
      // an item that is about to be hidden; {btn: null} when none is left; null
      // when focus is elsewhere.
      function nextFocus(shown) {
        var active = doc.activeElement;
        if (!active) return null;
        var at = -1;
        for (var i = 0; i < items.length; i++) {
          if (all(items[i].el, '[data-agenda-star]').indexOf(active) >= 0) at = i;
        }
        if (at < 0 || shown.indexOf(items[at]) >= 0) return null;
        var pick = null;
        for (var j = at + 1; j < items.length && !pick; j++) if (shown.indexOf(items[j]) >= 0) pick = items[j];
        for (var k = at - 1; k >= 0 && !pick; k--) if (shown.indexOf(items[k]) >= 0) pick = items[k];
        return { btn: pick ? pick.el.querySelector('[data-agenda-star]') : null };
      }

      function toggle(id) {
        stars = readStars(st, key); // other tabs may have written since this page loaded
        var i = stars.indexOf(id);
        if (i >= 0) stars.splice(i, 1);
        else if (stars.length < MAX) stars.push(id);
        else return;
        writeStars(st, key, stars);
        paint();
      }

      if (win.addEventListener) {
        win.addEventListener('storage', function (e) {
          if (e && e.key !== key) return;
          stars = readStars(st, key);
          paint();
        });
        win.addEventListener('pageshow', function () { stars = readStars(st, key); paint(); });
      }

      buttons.forEach(function (b) {
        var id = normId(b.getAttribute('data-agenda-star'));
        if (!id) return;
        b.hidden = false;
        b.addEventListener('click', function () { toggle(id); });
      });
      paint();
    } catch (e) { /* never break the page */ }
  }

  function setHidden(root, sel, hidden) {
    var el = root.querySelector(sel);
    if (el) el.hidden = hidden;
  }

  var DRAFT = 'hm-agenda:cfp-draft';
  // SKIP are the fields a draft never keeps: the form token, the honeypot, the
  // edit token and the consent, which stays an active choice of the visitor.
  var SKIP = { ft: 1, website: 1, token: 1, consent: 1 };
  var KEEPLESS = { hidden: 1, checkbox: 1, radio: 1, submit: 1, button: 1, file: 1, password: 1 };

  // session answers the usable sessionStorage, or null when it is missing or blocked.
  function session(win) {
    try {
      var s = win.sessionStorage;
      s.setItem(DRAFT + ':test', '1');
      s.removeItem(DRAFT + ':test');
      return s;
    } catch (e) {
      return null;
    }
  }

  // draftFields lists the form fields a draft keeps.
  function draftFields(form) {
    var out = [];
    var els = form.elements || [];
    for (var i = 0; i < els.length; i++) {
      var f = els[i];
      if (f && f.name && !SKIP[f.name] && !KEEPLESS[String(f.type || '').toLowerCase()]) out.push(f);
    }
    return out;
  }

  // proposalForm is the first call-for-proposals form that is not the withdraw form.
  function proposalForm(doc) {
    var forms = doc.querySelectorAll('form.cfp-form');
    for (var i = 0; i < forms.length; i++) {
      if (!/\/cfp\/withdraw$/.test(String(forms[i].action || forms[i].getAttribute('action') || ''))) return forms[i];
    }
    return null;
  }

  // COPIED are the attributes a field keeps when it becomes a text area.
  var COPIED = ['id', 'name', 'maxlength', 'aria-invalid', 'aria-describedby'];

  // storedText is the text of a long field. A text input drops line breaks
  // from .value, so the page carries the real text in data-value (the input
  // shows it with spaces for a visitor without script). It is used unless the
  // visitor already changed the field.
  function storedText(inp) {
    var attr = inp.getAttribute('value');
    var real = inp.getAttribute('data-value');
    if (real === null || real === undefined) real = attr;
    if (attr === null || attr === undefined) return inp.value;
    var shown = String(attr).replace(/[\r\n]/g, '');
    return inp.value === shown || inp.value === String(attr) ? String(real) : inp.value;
  }

  // textAreas turns the long-text inputs of the proposal form (marked
  // data-rows) into text areas. The host allows no changing text inside a
  // textarea tag, so the page carries single-line inputs and a visitor without
  // script keeps those. The value, required and the other attributes move over.
  function textAreas(doc, form) {
    var inputs = form.querySelectorAll('input[data-rows]');
    for (var i = 0; i < inputs.length; i++) {
      var inp = inputs[i];
      var ta = doc.createElement('textarea');
      COPIED.forEach(function (a) {
        var v = inp.getAttribute(a);
        if (v !== null && v !== undefined) ta.setAttribute(a, v);
      });
      ta.setAttribute('rows', inp.getAttribute('data-rows'));
      if (inp.required) ta.required = true;
      ta.value = storedText(inp);
      var typing = doc.activeElement === inp;
      var from = inp.selectionStart, to = inp.selectionEnd;
      inp.replaceWith(ta);
      if (typing) {
        ta.focus();
        try { if (typeof from === 'number') ta.setSelectionRange(from, to); } catch (e) { /* the caret stays at the end */ }
      }
    }
  }

  // cfpDraft keeps what the visitor typed in this tab when a proposal post
  // comes back with an error, puts it back and moves focus to the first field
  // to fix (else to the alert). Consent is never restored. A sent or saved
  // proposal clears the draft. Nothing leaves the browser.
  function cfpDraft(win, doc) {
    try {
      var first = proposalForm(doc);
      if (first) textAreas(doc, first);
    } catch (e) { /* the one-line inputs stay */ }
    try {
      var st = session(win);
      if (!st) return;
      if (/[?&]cfp=(sent|saved)(&|$)/.test(String((win.location && win.location.search) || ''))) st.removeItem(DRAFT);
      var form = proposalForm(doc);
      if (!form) return;
      var action = String(form.action || form.getAttribute('action') || '');
      form.addEventListener('submit', function () {
        try {
          var values = {};
          draftFields(form).forEach(function (f) { values[f.name] = String(f.value); });
          st.setItem(DRAFT, JSON.stringify({ action: action, values: values }));
        } catch (e) { /* the post goes on without a draft */ }
      });
      var alert = doc.getElementById('cfp-alert');
      if (!alert) return;
      var saved = JSON.parse(st.getItem(DRAFT) || 'null');
      if (saved && saved.action === action && saved.values) {
        draftFields(form).forEach(function (f) {
          if (typeof saved.values[f.name] === 'string') f.value = saved.values[f.name];
        });
      }
      (form.querySelector('[aria-invalid="true"]') || alert).focus();
    } catch (e) { /* never break the page */ }
  }

  var api = {
    normId: normId, basePath: basePath, readStars: readStars, writeStars: writeStars,
    overlaps: overlaps, clashes: clashes, hhmm: hhmm, icsHref: icsHref, run: run, cfpDraft: cfpDraft
  };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  if (typeof document !== 'undefined' && typeof window !== 'undefined') {
    // currentScript is only set while the script first runs: read it here.
    run(window, document, (document.currentScript && document.currentScript.src) || '');
    cfpDraft(window, document);
  }
})();
