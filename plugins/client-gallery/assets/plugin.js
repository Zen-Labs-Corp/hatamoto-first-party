// Client gallery: arrow keys and swipe on the single file page. Optional:
// every link works without this script. It does nothing on other pages.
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

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { swipeDirection: swipeDirection, keyTarget: keyTarget };
  }
  if (typeof document === 'undefined') return;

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
