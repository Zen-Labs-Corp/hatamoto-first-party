// Run with: node jstest/book-time_test.js
const assert = require("node:assert/strict");
const b = require("../widgets/book-time/island.js");

class Node {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.attrs = {};
    this.handlers = {};
    this.textContent = "";
    this.className = "";
    this.disabled = false;
    this.hidden = false;
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = [...kids]; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  click() { return this.handlers.click(); }
  all(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) c.all(pred, out);
    return out;
  }
  byClass(cls) { return this.all((n) => n.className.split(" ").includes(cls)); }
  // text is the node's own text plus its children's.
  text() { return this.textContent + this.children.map((c) => c.text()).join(" "); }
  querySelector(sel) {
    if (sel.startsWith("[")) return this.all((n) => sel.slice(1, -1) in n.attrs)[0] || null;
    return this.byClass(sel.slice(1))[0] || null;
  }
}

function answer(status, body) {
  return { ok: status >= 200 && status < 300, status, json: async () => body };
}

const flush = () => new Promise((r) => setImmediate(r));

const DAYS = [
  { date: "2026-04-08", places_left: 0, status: "full" },
  { date: "2026-04-09", places_left: 3, status: "few" },
  { date: "2026-04-10", places_left: 14, status: "open" },
];
const TIMES = [
  { id: 11, time: "18:00", minutes: 120, places_left: 3, status: "open", whole_ok: false, min_party: 1, max_party: 10, types: null, notice_hours: 2 },
  { id: 12, time: "20:30", minutes: 90, places_left: 0, status: "full", whole_ok: false, min_party: 1, max_party: 10, types: null, notice_hours: 2 },
];
const SLOTS = { ok: true, zone: "Europe/Lisbon", city: "Lisbon", from: "2026-04-01", to: "2026-05-01", days: DAYS, day: "2026-04-09", times: TIMES, meeting_point: null };

// setup mounts a box with one no-script time row inside and a fake clock.
function setup(route, entry = "e1") {
  const doc = { createElement: (t) => new Node(t) };
  const box = new Node("div");
  Object.assign(box.attrs, { "data-slots-api": "/p/event-tickets/slots", "data-token-api": "/p/event-tickets/token", "data-api": "/p/event-tickets/rsvp" });
  const list = new Node("div");
  list.className = "times-list";
  if (entry) {
    const row = new Node("div");
    row.attrs["data-entry"] = entry;
    list.append(row);
  }
  const note = new Node("p");
  note.className = "note";
  box.append(list, note);
  const calls = [];
  const env = {
    doc,
    now: () => new Date(2026, 3, 8, 12).getTime(),
    fetch: async (url, opt = {}) => {
      calls.push({ url, method: opt.method || "GET", body: opt.body ? JSON.parse(opt.body) : null });
      return route(url, opt);
    },
  };
  return { box, env, calls, list, note };
}

async function main() {
  assert.deepEqual(b.monthSpan(2026, 12), { from: "2026-12-01", to: "2027-01-01" });
  assert.deepEqual(b.monthSpan(2026, 4), { from: "2026-04-01", to: "2026-05-01" });
  assert.equal(b.dayLabel("2026-04-09", DAYS[1]), "Thu 9 April, 3 places left");
  assert.equal(b.dayLabel("2026-04-08", DAYS[0]), "Wed 8 April, full");
  assert.equal(b.safePath("//evil.example"), "");

  // no entry: a message, no fetch
  {
    const h = setup(async () => answer(200, SLOTS), "");
    const p = b.mount(h.box, h.env);
    await flush();
    assert.equal(h.calls.length, 0);
    assert.equal(p.live.textContent, b.NONE);
  }

  // render: URL, calendar, times, zone, live region
  {
    const h = setup(async () => answer(200, SLOTS));
    const p = b.mount(h.box, h.env);
    await flush();
    assert.equal(h.list.hidden, true);
    assert.equal(h.note.hidden, true);
    assert.equal(h.calls[0].url, "/p/event-tickets/slots/e1?from=2026-04-01&to=2026-05-01");
    assert.equal(p.live.attrs.role, "status");
    assert.equal(p.view.byClass("zone")[0].textContent, "times in Lisbon time");
    const days = p.view.byClass("day");
    assert.equal(days.length, 30);
    assert.equal(days[7].disabled, false, "full day stays pickable to read its times");
    assert.equal(days[10].disabled, true, "a day without times");
    assert.equal(days[8].attrs["aria-pressed"], "true");
    assert.equal(days[9].attrs["aria-pressed"], "false");
    assert.equal(days[8].attrs["aria-label"], "Thu 9 April, 3 places left");
    const times = p.view.byClass("time-button");
    assert.equal(times.length, 2);
    assert.equal(times[0].text().replace(/\s+/g, " ").trim(), "18:00 2 h 3 left");
    assert.equal(times[1].disabled, true);
    assert.equal(times[1].attrs["aria-disabled"], "true");
    assert.equal(times[1].byClass("left")[0].textContent, "Full");
    assert.equal(p.view.byClass("note")[0].textContent, "Booking closes 2 hours before the start.");
    assert.equal(p.view.byClass("prev")[0].disabled, true, "no month before the current one");
    assert.equal(p.live.textContent, "Times for Thu 9 April loaded");

    // choosing a day asks for its times
    await p.view.byClass("day")[7].click();
    assert.equal(h.calls.at(-1).url, "/p/event-tickets/slots/e1?from=2026-04-01&to=2026-05-01&day=2026-04-08");
    // next month, then previous is allowed
    await p.view.byClass("next")[0].click();
    assert.equal(h.calls.at(-1).url, "/p/event-tickets/slots/e1?from=2026-05-01&to=2026-06-01");
    assert.equal(p.view.byClass("prev")[0].disabled, false);

    // picking a time marks it and tells the live region
    const t = p.view.byClass("time-button")[0];
    await t.click();
    assert.equal(p.view.byClass("time-button")[0].attrs["aria-pressed"], "true");
    assert.equal(p.live.textContent, "3 places left at 18:00");
    assert.equal(p.state.time.slot, 11);
  }

  // a host error shows the later text only
  {
    const h = setup(async () => answer(503, { ok: false, error: "db: secret" }));
    const p = b.mount(h.box, h.env);
    await flush();
    assert.equal(p.live.textContent, b.LATER);
  }

  console.log("book-time ok");
}

let done = false;
process.on("exit", (c) => { if (!done && c === 0) { console.error("book-time: test never finished"); process.exitCode = 1; } });
main().then(() => { done = true; }).catch((e) => { console.error(e); process.exit(1); });
