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
    this.value = "";
    this.name = "";
    this.checked = false;
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = [...kids]; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  removeAttribute(k) { delete this.attrs[k]; }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
  focus() { Node.focused = this; }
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
  const doc = { createElement: (t) => new Node(t), get activeElement() { return Node.focused || null; } };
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
  const timers = [];
  let t = new Date(2026, 3, 8, 12).getTime();
  const env = {
    doc,
    now: () => t,
    delay: (fn, ms) => timers.push({ fn, at: t + ms }),
    fetch: async (url, opt = {}) => {
      calls.push({ url, method: opt.method || "GET", body: opt.body ? JSON.parse(opt.body) : null });
      return route(url, opt);
    },
  };
  // advance moves the clock and runs the timers that are due, in order.
  async function advance(ms) {
    const end = t + ms;
    for (;;) {
      timers.sort((a, b) => a.at - b.at);
      if (!timers.length || timers[0].at > end) break;
      const x = timers.shift();
      t = Math.max(t, x.at);
      x.fn();
      await flush();
    }
    t = end;
  }
  return { box, env, calls, list, note, advance };
}

const TYPES = [
  { id: 1, name: "Adult", price: "\u20ac29.00", price_cents: 2900, seats_each: 1, whole_slot: false },
  { id: 2, name: "Family", price: "\u20ac90.00", price_cents: 9000, seats_each: 4, whole_slot: false },
  { id: 3, name: "Student", price: "\u20ac25.00", price_cents: 2500, seats_each: 1, whole_slot: false },
  { id: 9, name: "Whole walk", price: "\u20ac290.00", price_cents: 29000, seats_each: 1, whole_slot: true },
];

// router answers slots, token and quote; quote is a function of the request body.
function router(opts = {}) {
  return async (url, opt) => {
    if (url.startsWith("/p/event-tickets/token")) return answer(200, { token: "1.ab", types: opts.types || TYPES, fields: opts.fields || [], providers: opts.providers || ["stripe"] });
    if (opts.post && opt.method === "POST" && (url === "/p/event-tickets/checkout" || url === "/p/event-tickets/rsvp")) return opts.post(url, JSON.parse(opt.body));
    if (url === "/p/event-tickets/quote") return opts.quote ? opts.quote(JSON.parse(opt.body)) : answer(200, { ok: true, display: { total: "\u20ac83.00" } });
    const slots = JSON.parse(JSON.stringify(SLOTS));
    Object.assign(slots.times[0], opts.time || {});
    if (opts.meeting) slots.meeting_point = opts.meeting;
    return answer(200, slots);
  };
}

// pick mounts, picks the 18:00 time and waits for the party step.
async function pick(opts) {
  const h = setup(router(opts));
  const p = b.mount(h.box, h.env);
  await flush();
  await p.view.byClass("time-button")[0].click();
  await flush();
  return { h, p };
}

const byLabel = (p, label) => p.all((n) => n.attrs["aria-label"] === label)[0];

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
    const h = setup(router());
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

  // a type outside its sale window has no stepper and shows the server's text
  {
    const types = [
      { id: 1, name: "Adult", price: "10.00 USD", price_cents: 1000, seats_each: 1, sale_state: "on" },
      { id: 2, name: "Early", price: "8.00 USD", price_cents: 800, seats_each: 1, sale_state: "soon", sale_text: "On sale from 1 February" },
    ];
    const { p } = await pick({ types, time: { types: [1, 2], max_party: 10 } });
    assert.deepEqual(p.party.byClass("name").map((n) => n.textContent), ["Adult", "Early"]);
    assert.ok(byLabel(p.party, "More Adult"));
    assert.equal(byLabel(p.party, "More Early"), undefined);
    assert.equal(p.party.byClass("sale")[0].textContent, "On sale from 1 February");
  }

  // a host error shows the later text only
  {
    const h = setup(async () => answer(503, { ok: false, error: "db: secret" }));
    const p = b.mount(h.box, h.env);
    await flush();
    assert.equal(p.live.textContent, b.LATER);
  }

  // party: types filtered by the time, the stepper stops at the places left
  {
    const { h, p } = await pick({ time: { types: [1, 2], max_party: 10 } });
    assert.equal(h.calls.filter((c) => c.url.startsWith("/p/event-tickets/token")).length, 1);
    assert.equal(h.calls.find((c) => c.url.startsWith("/p/event-tickets/token")).url, "/p/event-tickets/token?event=e1");
    assert.deepEqual(p.party.byClass("name").map((n) => n.textContent), ["Adult", "Family"]);
    assert.equal(p.party.all((n) => n.tag === "h3")[0].textContent, "Who is coming  Thu 9 Apr \u00b7 18:00");
    assert.equal(p.party.byClass("left-line")[0].textContent, "0 of the 3 places left.");
    const more = byLabel(p.party, "More Family");
    assert.equal(more.disabled, true, "a family takes 4 places, 3 are left");
    assert.equal(byLabel(p.party, "Fewer Adult").disabled, true);
    const plus = byLabel(p.party, "More Adult");
    for (let i = 0; i < 3; i++) plus.click();
    assert.equal(p.party.byClass("count")[0].textContent, "3");
    assert.equal(plus.disabled, true);
    // a stepper that is focused at its limit keeps focus: aria-disabled, not disabled
    {
      const q = await pick({ time: { types: [1, 2], max_party: 10 } });
      const adult = byLabel(q.p.party, "More Adult");
      adult.click();
      adult.click();
      adult.focus();
      adult.click();
      assert.equal(adult.disabled, false, "the focused stepper is not disabled");
      assert.equal(adult.attrs["aria-disabled"], "true");
      assert.equal(Node.focused, adult);
      adult.click();
      assert.equal(q.p.party.byClass("count")[0].textContent, "3", "a click at the limit changes nothing");
      byLabel(q.p.party, "Fewer Adult").focus();
      byLabel(q.p.party, "Fewer Adult").click();
      assert.equal(adult.disabled, false, "back under the limit");
      assert.equal(adult.attrs["aria-disabled"], undefined);
      Node.focused = null;
    }
    assert.equal(p.party.byClass("totals")[0].attrs.role, "status");
    assert.equal(p.party.byClass("problem")[0].attrs.role, "alert");
    assert.equal(p.live.textContent, b.UPDATING);
    assert.equal(p.party.byClass("private").length, 0, "no private option when whole_ok is false");
    assert.equal(p.party.byClass("continue")[0].disabled, true, "no total yet");
    await h.advance(500);
    assert.equal(p.live.textContent, "3 of the 3 places left. Total \u20ac83.00", "places and total in one announcement");
  }

  // quote: payload, display total, Continue gated by min_party
  {
    const { h, p } = await pick({ time: { whole_ok: true, min_party: 2, types: null } });
    assert.equal(p.party.byClass("name").length, 3, "the whole-slot type is not a row");
    const plus = byLabel(p.party, "More Adult");
    plus.click();
    await h.advance(500);
    const q = h.calls.filter((c) => c.url === "/p/event-tickets/quote").at(-1);
    assert.deepEqual(q.body, { event: "e1", slot: 11, items: [{ type: 1, qty: 1 }], coupon: "" });
    assert.equal(p.party.byClass("totals")[0].textContent, "Total \u20ac83.00");
    assert.equal(p.party.byClass("continue")[0].disabled, true, "one ticket, minimum two");
    plus.click();
    await h.advance(500);
    assert.equal(p.party.byClass("continue")[0].disabled, false);

    // private: one whole-slot ticket, steppers locked
    assert.equal(p.party.byClass("private-line")[0].textContent, "Make it private: book the whole 18:00 time for your group, up to 3 people: \u20ac290.00.");
    p.party.byClass("private")[0].click();
    await h.advance(500);
    assert.equal(p.party.byClass("private")[0].attrs["aria-pressed"], "true");
    assert.equal(plus.disabled, true);
    const pq = h.calls.filter((c) => c.url === "/p/event-tickets/quote").at(-1);
    assert.deepEqual(pq.body.items, [{ type: 9, qty: 1 }]);
    assert.equal(pq.body.slot, 11);
  }

  // refusals from the quote route
  for (const [error, text] of [["slot_full", b.FULL_NOW], ["slot_closed", b.CLOSED_NOW], ["party", "Choose between 1 and 10 tickets."]]) {
    const { h, p } = await pick({ quote: () => answer(409, { ok: false, error }) });
    byLabel(p.party, "More Adult").click();
    await h.advance(500);
    assert.equal(p.party.byClass("problem")[0].textContent, text);
    assert.equal(p.live.textContent, text, "the refusal is announced too");
    assert.equal(p.party.byClass("continue")[0].disabled, true);
  }

  // details: fill the form and press the button
  const fill = (p, name, email) => {
    const inputs = p.details.all((n) => n.tag === "input");
    inputs.find((n) => n.name === "name").value = name;
    inputs.find((n) => n.name === "email").value = email;
    return inputs;
  };
  const FIELDS = [{ key: "allergies", label: "Food allergies", kind: "text", required: false }, { key: "mobile", label: "Mobile", kind: "text", required: true }];
  async function toDetails(opts, adults = 2) {
    const { h, p } = await pick(opts);
    for (let i = 0; i < adults; i++) byLabel(p.party, "More Adult").click();
    await h.advance(3500);
    p.party.byClass("continue")[0].click();
    return { h, p };
  }
  const inputOf = (p, name) => p.details.all((n) => n.name === name)[0];

  // priced payload: exact keys, no price
  {
    const { h, p } = await toDetails({ fields: FIELDS, post: () => answer(200, { ok: true, redirect: "https://checkout.stripe.com/c/pay/x" }) });
    assert.equal(p.details.byClass("field").length, 4 + 1);
    const labels = p.details.all((n) => n.tag === "label").map((n) => n.textContent);
    assert.deepEqual(labels, ["Name (required)", "Email (required)", "Food allergies", "Mobile (required)", "Promo code"]);
    const holdNote = p.details.byClass("note").map((n) => n.textContent).find((t) => t.includes("held"));
    assert.equal(holdNote, "Your places are held for a few minutes while you pay.", "no minutes: the hold length is a setting");
    const goTo = [];
    h.env.go = (u) => goTo.push(u);
    // missing answers: marked, nothing posted
    p.details.byClass("pay")[0].click();
    await flush();
    assert.equal(inputOf(p, "name").attrs["aria-invalid"], "true");
    assert.equal(inputOf(p, "name").attrs.autocomplete, "name");
    assert.equal(inputOf(p, "email").attrs.autocomplete, "email");
    assert.equal(inputOf(p, "website").attrs.autocomplete, "off", "the honeypot stays off");
    const errOf = (name) => p.details.all((n) => n.id === inputOf(p, name).attrs["aria-describedby"])[0];
    assert.equal(errOf("name").textContent, "Enter your name.");
    assert.equal(errOf("name").hidden, false);
    assert.equal(errOf("email").textContent, "Enter an email address, for example name@example.com.");
    assert.equal(errOf("mobile").textContent, "This field is required.");
    assert.equal(inputOf(p, "allergies").attrs["aria-describedby"], undefined, "an optional field has no error");
    assert.equal(h.calls.some((c) => c.url.endsWith("/checkout")), false);
    fill(p, "Ana Example", "ana@example.com");
    inputOf(p, "mobile").value = "+351 000 000 000";
    p.details.byClass("pay")[0].click();
    await flush();
    await flush();
    assert.equal(inputOf(p, "name").attrs["aria-describedby"], undefined, "a fixed field loses its error");
    assert.equal(p.details.byClass("error").every((n) => n.hidden && n.textContent === ""), true);
    const post = h.calls.find((c) => c.url === "/p/event-tickets/checkout");
    assert.deepEqual(Object.keys(post.body).sort(), ["answers", "coupon", "email", "event", "items", "name", "provider", "slot", "token", "website"]);
    assert.equal(post.body.slot, 11);
    assert.equal(post.body.provider, "stripe");
    assert.deepEqual(post.body.answers, { allergies: "", mobile: "+351 000 000 000" });
    assert.deepEqual(goTo, ["https://checkout.stripe.com/c/pay/x"]);
  }

  // a redirect to a host that is not a provider is refused
  {
    const { h, p } = await toDetails({ post: () => answer(200, { ok: true, redirect: "https://evil.example/pay" }) });
    const goTo = [];
    h.env.go = (u) => goTo.push(u);
    fill(p, "Ana Example", "ana@example.com");
    p.details.byClass("pay")[0].click();
    await flush();
    await flush();
    assert.deepEqual(goTo, []);
    assert.equal(p.live.textContent, b.LATER);
    assert.equal(b.redirectOK("https://www.paypal.com/x"), true);
    assert.equal(b.redirectOK("https://www.paypal.com:444/x"), false);
  }

  assert.equal(b.CLIENT_HOLDS, "Too many open bookings from your connection. Finish or wait a few minutes.");
  // too many open bookings for the email says so; any other 429 stays generic
  for (const [body, text] of [[{ ok: false, error: "holds" }, b.HOLDS], [{ ok: false, error: "client_holds" }, b.CLIENT_HOLDS], [{ ok: false, error: "busy" }, b.BUSY], [{ ok: false }, b.LATER]]) {
    const { p } = await toDetails({ post: () => answer(429, body) });
    fill(p, "Ana Example", "ana@example.com");
    p.details.byClass("pay")[0].click();
    await flush();
    await flush();
    assert.equal(p.live.textContent, text);
  }

  // the details step shows no stale places-left line or announcement; Back brings the line back
  {
    const { p } = await toDetails();
    assert.equal(p.party.byClass("left-line")[0].hidden, true);
    assert.equal(p.live.textContent, "");
    p.details.byClass("back")[0].click();
    assert.equal(p.party.byClass("left-line")[0].hidden, false);
  }

  // loading the times is announced until they arrive
  {
    let release;
    const gate = new Promise((res) => { release = res; });
    const h = setup(async () => { await gate; return answer(200, SLOTS); });
    const p = b.mount(h.box, h.env);
    await flush();
    assert.equal(p.live.textContent, b.LOADING);
    release();
    await flush();
    await flush();
    assert.equal(p.live.textContent, "Times for Thu 9 April loaded");
  }

  // a full time goes back to the times, reloaded
  {
    const { h, p } = await toDetails({ post: () => answer(409, { ok: false, error: "slot_full" }) });
    fill(p, "Ana Example", "ana@example.com");
    const before = h.calls.filter((c) => c.url.startsWith("/p/event-tickets/slots")).length;
    p.details.byClass("pay")[0].click();
    await flush();
    await flush();
    await flush();
    assert.equal(h.calls.filter((c) => c.url.startsWith("/p/event-tickets/slots")).length, before + 1);
    assert.equal(h.calls.filter((c) => c.url.startsWith("/p/event-tickets/slots")).at(-1).url, "/p/event-tickets/slots/e1?from=2026-04-01&to=2026-05-01&day=2026-04-09");
    assert.equal(p.live.textContent, b.FULL_NOW);
    assert.equal(p.details.children.length, 0);
    assert.equal(p.view.hidden, false);
    assert.equal(p.party.children.length, 0);
  }

  // a free cart posts to /rsvp and shows the confirmation
  const FREE = TYPES.map((x) => ({ ...x, price: "Free", price_cents: 0 }));
  {
    const meeting = { name: "Lighthouse steps", address: "Quay Street 4", directions: "Look for the green flag.", map_url: "https://maps.example.com/?q=x" };
    const { h, p } = await toDetails({ types: FREE, meeting, post: () => answer(200, { ok: true, tickets: ["/p/event-tickets/ticket/aa.bb", "/p/event-tickets/ticket/cc.dd"] }) });
    assert.equal(p.details.byClass("pay")[0].textContent, "Book");
    assert.equal(p.details.all((n) => n.name === "coupon").length, 0);
    fill(p, "Ana Example", "ana@example.com");
    p.details.byClass("pay")[0].click();
    await flush();
    await flush();
    const post = h.calls.find((c) => c.url === "/p/event-tickets/rsvp");
    assert.deepEqual(Object.keys(post.body).sort(), ["answers", "email", "event", "items", "name", "slot", "token", "website"]);
    assert.equal(post.body.slot, 11);
    assert.equal(p.details.all((n) => n.tag === "h3")[0].textContent, "You're booked.");
    assert.equal(p.details.byClass("summary")[0].textContent, "Thu 9 April, 18:00 \u00b7 2 guests");
    assert.equal(p.details.byClass("meet")[0].textContent, "Meet at Lighthouse steps, Quay Street 4.");
    assert.equal(p.details.byClass("directions")[0].textContent, "Look for the green flag.");
    const links = p.details.all((n) => n.tag === "a").map((n) => [n.textContent, n.attrs.href]);
    assert.deepEqual(links, [
      ["Open in maps", "https://maps.example.com/?q=x"],
      ["Add to calendar", "/p/event-tickets/ticket/aa.bb/event.ics"],
      ["Ticket 1", "/p/event-tickets/ticket/aa.bb"],
      ["Ticket 2", "/p/event-tickets/ticket/cc.dd"],
    ]);
  }

  // no map link unless it is https
  {
    const meeting = { name: "Steps", address: "", directions: "", map_url: "http://maps.example.com/?q=x" };
    const { h, p } = await toDetails({ types: FREE, meeting, post: () => answer(200, { ok: true, tickets: ["/p/event-tickets/ticket/aa.bb"] }) });
    fill(p, "Ana Example", "ana@example.com");
    p.details.byClass("pay")[0].click();
    await flush();
    await flush();
    assert.deepEqual(p.details.all((n) => n.tag === "a").map((n) => n.textContent), ["Add to calendar", "Ticket"]);
  }

  // the calendar has a weekday header, hidden from screen readers (the day labels name the weekday)
  {
    const h = setup(router());
    const p = b.mount(h.box, h.env);
    await flush();
    const dow = p.view.byClass("dow");
    assert.deepEqual(dow.map((n) => n.textContent), ["M", "T", "W", "T", "F", "S", "S"]);
    assert.ok(dow.every((n) => n.attrs["aria-hidden"] === "true"));
    assert.equal(p.view.byClass("days")[0].children[0], dow[0], "header cells come first");
  }

  // keyboard focus survives a day or month pick (the pressed control is replaced)
  {
    const h = setup(router());
    const p = b.mount(h.box, h.env);
    await flush();
    await p.view.byClass("day")[9].click();
    await flush();
    const days = p.view.byClass("day");
    const pressed = days.find((d) => d.attrs["aria-pressed"] === "true"); // the fake answers for 9 April
    assert.ok(pressed && Node.focused === pressed, "the picked day has focus");
    await p.view.byClass("next")[0].click();
    await flush();
    assert.equal(Node.focused, p.view.byClass("next")[0], "the next-month button keeps focus");
    await p.view.byClass("prev")[0].click();
    await flush();
    assert.equal(Node.focused, p.view.byClass("step")[0], "a disabled previous button hands focus to the heading");
  }

  console.log("book-time ok");
}

let done = false;
process.on("exit", (c) => { if (!done && c === 0) { console.error("book-time: test never finished"); process.exitCode = 1; } });
main().then(() => { done = true; }).catch((e) => { console.error(e); process.exit(1); });
