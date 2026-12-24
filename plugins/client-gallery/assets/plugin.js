// Client gallery: hearts without a page reload, arrow keys and swipe on the
// single file page. Optional: every link and form works without this script.
(function () {
  'use strict';

  var SWIPE_MIN = 50;

  // swipeDirection maps a touch movement to 'prev', 'next' or '' (too short or mostly vertical).
  function swipeDirection(dx, dy) {
    if (Math.abs(dx) <= SWIPE_MIN || Math.abs(dx) <= Math.abs(dy)) return '';
    return dx > 0 ? 'prev' : 'next';
  }

  // keyTarget maps a key name to the link to follow: 'prev', 'next', 'back' or ''.
  function keyTarget(key) {
    if (key === 'ArrowLeft') return 'prev';
    if (key === 'ArrowRight') return 'next';
    if (key === 'Escape') return 'back';
    return '';
  }

  // heartBody encodes [name, value] pairs as a form body.
  function heartBody(entries) {
    return entries.map(function (e) {
      return encodeURIComponent(e[0]) + '=' + encodeURIComponent(e[1]);
    }).join('&');
  }

  // refreshHearts replaces every heart form of the page whose file has a form in
  // the fetched document, so buttons disabled at the limit follow the new state.
  // adopt copies a node of the fetched document into the page.
  function refreshHearts(here, fresh, adopt) {
    var byFile = {};
    Array.prototype.forEach.call(fresh, function (f) {
      var id = f.querySelector('input[name=file]');
      if (id) byFile[id.value] = f;
    });
    Array.prototype.forEach.call(here, function (f) {
      var id = f.querySelector('input[name=file]');
      if (id && byFile[id.value]) f.replaceWith(adopt(byFile[id.value]));
    });
  }

  // focusHeart focuses the enabled heart of the form for file id; true when it did.
  function focusHeart(forms, id) {
    for (var i = 0; i < forms.length; i++) {
      var f = forms[i].querySelector('input[name=file]');
      var b = forms[i].querySelector('.cg-heart');
      if (f && f.value === id && b && !b.disabled) {
        b.focus({ preventScroll: true });
        return true;
      }
    }
    return false;
  }

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { swipeDirection: swipeDirection, keyTarget: keyTarget, heartBody: heartBody, refreshHearts: refreshHearts, focusHeart: focusHeart };
  }
  if (typeof document === 'undefined') return;

  // fields lists the form's fields plus the pressed button.
  function fields(form, submitter) {
    var out = [];
    Array.prototype.forEach.call(form.elements, function (el) {
      if (el.name && el.type !== 'submit' && !el.disabled) out.push([el.name, el.value]);
    });
    if (submitter && submitter.name) out.push([submitter.name, submitter.value]);
    return out;
  }

  // sameFile finds the form of the same file in a freshly loaded page.
  function sameFile(doc, form) {
    var want = form.querySelector('input[name=file]');
    var forms = doc.querySelectorAll('form.cg-heart-form');
    for (var i = 0; i < forms.length; i++) {
      var f = forms[i].querySelector('input[name=file]');
      if (want && f && f.value === want.value) return forms[i];
    }
    return null;
  }

  // plain sends the form the ordinary way, keeping the pressed button.
  function plain(form, submitter) {
    if (submitter && submitter.name) {
      var h = document.createElement('input');
      h.type = 'hidden';
      h.name = submitter.name;
      h.value = submitter.value;
      form.appendChild(h);
    }
    form.submit();
  }

  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!form || !form.classList || !form.classList.contains('cg-heart-form')) return;
    e.preventDefault();
    var submitter = e.submitter;
    var fileEl = form.querySelector('input[name=file]');
    var fileId = fileEl ? fileEl.value : '';
    var nearEl = form.querySelector('input[name=near]');
    fetch(form.action, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: heartBody(fields(form, submitter)),
      credentials: 'same-origin',
    }).then(function (res) {
      if (!res.ok) throw new Error('status ' + res.status);
      return res.text();
    }).then(function (text) {
      var doc = new DOMParser().parseFromString(text, 'text/html');
      var next = sameFile(doc, form);
      if (!next && nearEl) {
        // Favourites: the un-picked tile left the list; swap the section and focus its neighbour.
        var fresh = doc.querySelector('section.cg-picks');
        var section = document.querySelector('section.cg-picks');
        if (!fresh || !section) throw new Error('no section');
        section.replaceWith(document.importNode(fresh, true));
        if (!focusHeart(document.querySelectorAll('form.cg-heart-form'), nearEl.value)) {
          var back = document.querySelector('.cg-back');
          if (back) back.focus({ preventScroll: true });
        }
        return;
      }
      if (!next) throw new Error('no form');
      form.replaceWith(document.importNode(next, true));
      refreshHearts(document.querySelectorAll('form.cg-heart-form'), doc.querySelectorAll('form.cg-heart-form'),
        function (n) { return document.importNode(n, true); });
      // The count changes in place so the status wrapper announces it.
      var now = doc.querySelectorAll('.cg-count');
      var here = document.querySelectorAll('.cg-count');
      for (var i = 0; i < here.length && i < now.length; i++) here[i].textContent = now[i].textContent;
      // refreshHearts replaced the new form too, so focus comes last.
      focusHeart(document.querySelectorAll('form.cg-heart-form'), fileId);
    }).catch(function () { plain(form, submitter); });
  });

  var nav = document.querySelector('.cg .cg-nav');
  if (!nav) return;

  var selectors = { prev: 'a[rel=prev]', next: 'a[rel=next]', back: 'a:not([rel])' };

  // go follows the link of a target, if the page has it.
  function go(target) {
    var a = target && nav.querySelector(selectors[target]);
    if (a && a.getAttribute('href')) window.location.href = a.getAttribute('href');
  }

  document.addEventListener('keydown', function (e) {
    var tag = e.target && e.target.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || e.altKey || e.ctrlKey || e.metaKey) return;
    var target = keyTarget(e.key);
    if (target) go(target);
  });

  var figure = document.querySelector('.cg .cg-photo');
  if (figure) {
    var start = null;
    figure.addEventListener('touchstart', function (e) {
      var t = e.changedTouches && e.changedTouches[0];
      start = t ? { x: t.clientX, y: t.clientY } : null;
    }, { passive: true });
    figure.addEventListener('touchend', function (e) {
      var t = e.changedTouches && e.changedTouches[0];
      if (!start || !t) return;
      go(swipeDirection(t.clientX - start.x, t.clientY - start.y));
      start = null;
    }, { passive: true });
  }

  var hint = document.querySelector('.cg [data-cg-hint]');
  if (hint) hint.hidden = false;
})();
