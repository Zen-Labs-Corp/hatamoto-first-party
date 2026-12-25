// Runs ui/app.js against a minimal DOM stub; no dependencies:
//   node admin_ui_test.js
'use strict';
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const src = fs.readFileSync(path.join(__dirname, 'ui', 'app.js'), 'utf8') +
  '\n;this.__t = { openProposal, decide, loadProposals };';

function node() {
  const listeners = {};
  return {
    hidden: false, disabled: false, value: '', textContent: '', checked: false, children: [],
    classList: { toggle() {}, add() {}, remove() {} }, listeners,
    addEventListener(name, fn) { (listeners[name] = listeners[name] || []).push(fn); },
    append(...kids) { this.children.push(...kids); },
    replaceChildren(...kids) { this.children = kids; },
    scrollIntoView() {},
  };
}

const els = {};
const document = {
  querySelector(sel) {
    if (sel.startsWith('input[name="c')) return { value: '4' };
    return (els[sel] = els[sel] || node());
  },
  createElement() { return node(); },
};

const calls = [];
let needsConfirm = false;
const detail = {
  id: 'p1', title: 'T', criteria: ['Relevance', 'Clarity'], role: 'owner', status: 'submitted',
  decision: {}, means: [], comments: [], speaker: {},
};
const hatamoto = {
  ready: Promise.resolve(),
  download() {},
  route(method, p, body) {
    calls.push({ method, p, body });
    if (p === '/admin/decision' && needsConfirm && !body.confirm) {
      return Promise.resolve({ status: 200, body: JSON.stringify({ needs_confirm: true }) });
    }
    let b = { ok: true, days: [], sessions: [], clashes: [], rooms: [] };
    if (p.startsWith('/admin/proposal/')) b = detail;
    else if (p === '/admin/proposals') b = { proposals: [{ id: 'p1' }] };
    return Promise.resolve({ status: 200, body: JSON.stringify(b) });
  },
};

const ctx = { document, hatamoto, console, Number, Object, JSON, Promise, String, Array };
vm.runInNewContext(src, ctx);
const { openProposal, loadProposals } = ctx.__t;

const tick = () => new Promise((r) => setTimeout(r, 0));
const click = async (sel) => {
  for (const fn of els[sel].listeners.click || []) fn({});
  await tick();
};
const decisions = () => calls.filter((c) => c.p === '/admin/decision');
let failed = false;
function check(ok, msg) {
  if (!ok) { console.error('FAIL: ' + msg); failed = true; }
}

(async () => {
  await tick();
  await loadProposals();
  await openProposal('p1');

  // Save and next posts the scores on a click; nothing listens to a form submit.
  calls.length = 0;
  await click('#r-save');
  const score = calls.find((c) => c.p === '/admin/score');
  check(score && score.method === 'POST', 'Save and next did not POST /admin/score');
  check(score && JSON.stringify(score.body.scores) === JSON.stringify({ Relevance: 4, Clarity: 4 }), 'scores body');
  check(els['#r-save'].disabled === false, 'Save and next stays disabled after saving');
  check(!Object.values(els).some((e) => e.listeners.submit), 'a submit listener is registered');

  // A decision mails the speaker only on the second press.
  await openProposal('p1');
  calls.length = 0;
  await click('#dec-declined');
  check(decisions().length === 0, 'first press sent the decision');
  check(els['#dec-msg'].textContent.includes('again'), 'first press shows no confirm line');
  await click('#dec-declined');
  check(decisions().length === 1, 'second press did not send exactly one decision');
  check(decisions()[0] && decisions()[0].body.outcome === 'declined' && decisions()[0].body.confirm === false, 'decision body');

  // Opening a proposal disarms the button.
  await openProposal('p1');
  await click('#dec-declined');
  await openProposal('p1');
  calls.length = 0;
  await click('#dec-declined');
  check(decisions().length === 0, 'arming survived opening a proposal');

  // The server is the authority: needs_confirm keeps the button armed and the
  // press after that sends confirm.
  needsConfirm = true;
  await openProposal('p1');
  calls.length = 0;
  await click('#dec-declined');
  await click('#dec-declined');
  check(decisions().length === 1 && decisions()[0].body.confirm === false, 'second press must not force confirm');
  check(els['#dec-msg'].textContent.includes('already has a mail'), 'needs_confirm shows the already-mailed line');
  await click('#dec-declined');
  check(decisions().length === 2 && decisions()[1].body.confirm === true, 'press after needs_confirm sends confirm');
  needsConfirm = false;

  if (failed) process.exit(1);
  console.log('ok');
})();
