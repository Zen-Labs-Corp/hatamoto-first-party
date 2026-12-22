// Book a time: the island of the Book a time widget. It asks the plugin's
// slots route for the days and times of one entry (places only, no buyer
// data), shows a month of days and the times of the chosen day, and keeps the
// choice for the next steps. Text is set with textContent only.
"use strict";

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const LATER = "Could not load the times. Try again later.";
const NONE = "No times to book right now.";
const FULL_NOW = "This time is full now. Pick another time.";
const CLOSED_NOW = "This time is no longer open.";

// The route drops a post whose token is younger than 3 seconds or older than an
// hour; the token is renewed before that. Totals are asked for once the buyer
// stops clicking.
const TOKEN_MIN_MS = 3100;
const TOKEN_RENEW_MS = 50 * 60 * 1000;
const QUOTE_MS = 400;

const pad = (n) => String(n).padStart(2, "0");

function safePath(p) {
  return typeof p === "string" && p.startsWith("/") && !p.startsWith("/".repeat(2)) ? p : "";
}

// monthSpan is the from and to dates (to is exclusive) of month m (1 to 12).
function monthSpan(y, m) {
  const ny = m === 12 ? y + 1 : y;
  const nm = m === 12 ? 1 : m + 1;
  return { from: y + "-" + pad(m) + "-01", to: ny + "-" + pad(nm) + "-01" };
}

function parts(d) {
  const [y, m, n] = d.split("-").map(Number);
  return { y, m, n, wd: (new Date(Date.UTC(y, m - 1, n)).getUTCDay() + 6) % 7 };
}

// longDate is "Wed 9 April".
function longDate(d) {
  const p = parts(d);
  return DAYS[p.wd] + " " + p.n + " " + MONTHS[p.m - 1];
}

// dayLabel is the spoken name of a day button: "Wed 9 April, 3 places left".
function dayLabel(d, info) {
  if (!info) return longDate(d) + ", no times";
  if (info.status === "full" || !(info.places_left > 0)) return longDate(d) + ", full";
  const n = info.places_left;
  return longDate(d) + ", " + n + (n === 1 ? " place" : " places") + " left";
}

// swapRoute is the quote or checkout route next to the RSVP route; empty when
// the RSVP route is not where it is expected.
function swapRoute(path, name) {
  return path.endsWith("/rsvp") ? path.slice(0, -"rsvp".length) + name : "";
}

function shortDate(d) {
  const p = parts(d);
  return DAYS[p.wd] + " " + p.n + " " + MONTHS[p.m - 1].slice(0, 3);
}

function duration(min) {
  if (min < 60) return min + " min";
  return Math.floor(min / 60) + " h" + (min % 60 ? " " + (min % 60) + " min" : "");
}

function make(doc, tag, cls, text) {
  const e = doc.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

function button(doc, cls, text, label, fn) {
  const b = make(doc, "button", cls, text);
  b.type = "button";
  if (label) b.setAttribute("aria-label", label);
  b.addEventListener("click", fn);
  return b;
}

// mount builds the picker in box. env carries the document, fetch and clock.
function mount(box, env) {
  const doc = env.doc;
  const holder = box.querySelector("[data-entry]");
  const entry = holder ? holder.getAttribute("data-entry") || "" : "";
  const api = safePath(box.getAttribute("data-slots-api"));
  const live = make(doc, "p", "status");
  live.setAttribute("role", "status");
  live.setAttribute("aria-live", "polite");
  const view = make(doc, "div", "picker");
  const party = make(doc, "div", "party");
  const list = box.querySelector(".times-list");
  const note = box.querySelector(".note");
  if (list) list.hidden = true;
  if (note) note.hidden = true;
  box.append(view, party, live);
  if (!entry || !api) {
    live.textContent = NONE;
    return { live, view };
  }

  const tokenApi = safePath(box.getAttribute("data-token-api"));
  const quoteApi = swapRoute(safePath(box.getAttribute("data-api")), "quote");
  const now = new Date(env.now());
  const base = { y: now.getFullYear(), m: now.getMonth() + 1 };
  const st = { y: base.y, m: base.m, data: null, day: "", time: null };
  let seq = 0;
  let seat = 0; // bumped when the party step is left, so late answers are dropped
  let token = "";
  let issued = 0;
  let types = [];

  async function load(y, m, day) {
    const mine = ++seq;
    const span = monthSpan(y, m);
    const url = api + "/" + encodeURIComponent(entry) + "?from=" + span.from + "&to=" + span.to + (day ? "&day=" + day : "");
    let body = null;
    try {
      const r = await env.fetch(url, { headers: { Accept: "application/json" } });
      if (r.ok) body = await r.json();
    } catch (e) { /* shown as LATER */ }
    if (mine !== seq) return;
    if (!body || body.ok !== true || !Array.isArray(body.days) || !Array.isArray(body.times)) {
      live.textContent = LATER;
      return;
    }
    st.y = y;
    st.m = m;
    st.data = body;
    st.day = typeof body.day === "string" ? body.day : "";
    st.time = null;
    seat++;
    party.replaceChildren();
    render();
    live.textContent = st.day ? "Times for " + longDate(st.day) + " loaded" : "No times this month";
  }

  function dayButtons() {
    const info = {};
    for (const d of st.data.days) info[d.date] = d;
    const total = new Date(Date.UTC(st.y, st.m, 0)).getUTCDate();
    const first = parts(st.y + "-" + pad(st.m) + "-01").wd;
    const cells = [];
    for (let i = 0; i < first; i++) cells.push(make(doc, "span", "pad"));
    for (let n = 1; n <= total; n++) {
      const date = st.y + "-" + pad(st.m) + "-" + pad(n);
      const i = info[date];
      const b = button(doc, "day" + (i && i.status === "few" ? " few" : ""), "", dayLabel(date, i), () => load(st.y, st.m, date));
      b.append(make(doc, "span", "num", String(n)));
      if (i && i.status !== "open") b.append(make(doc, "span", "state", i.status === "few" ? "few left" : "full"));
      b.disabled = !i;
      b.setAttribute("aria-pressed", date === st.day ? "true" : "false");
      cells.push(b);
    }
    return cells;
  }

  function timeButtons() {
    const out = [];
    for (const t of st.data.times) {
      const full = t.status === "full" || !(t.places_left > 0);
      const b = make(doc, "button", "time-button");
      b.type = "button";
      b.append(make(doc, "span", "at", t.time), make(doc, "span", "len", duration(t.minutes)), make(doc, "span", "left", full ? "Full" : t.places_left + " left"));
      if (full) {
        b.disabled = true;
        b.setAttribute("aria-disabled", "true");
      }
      b.setAttribute("aria-pressed", st.time && st.time.slot === t.id ? "true" : "false");
      b.addEventListener("click", () => choose(t));
      out.push(b);
    }
    return out;
  }

  function render() {
    const nav = make(doc, "div", "row");
    const prev = button(doc, "prev", "<", "Previous month", () => load(st.m === 1 ? st.y - 1 : st.y, st.m === 1 ? 12 : st.m - 1, ""));
    const next = button(doc, "next", ">", "Next month", () => load(st.m === 12 ? st.y + 1 : st.y, st.m === 12 ? 1 : st.m + 1, ""));
    prev.disabled = st.y * 12 + st.m <= base.y * 12 + base.m;
    nav.append(prev, make(doc, "strong", "month", MONTHS[st.m - 1] + " " + st.y), next);
    const heading = make(doc, "h3", "", (box.getAttribute("data-heading") || "").trim() || "Pick a day");
    heading.tabIndex = -1;
    const zone = make(doc, "p", "zone", st.data.city ? "times in " + st.data.city + " time" : "");
    const kids = [heading, nav, make(doc, "div", "days", ""), zone];
    kids[2].append(...dayButtons());
    if (st.day) {
      kids.push(make(doc, "h4", "", longDate(st.day)));
      const times = make(doc, "div", "times");
      times.append(...timeButtons());
      kids.push(times);
      const n = st.data.times.length ? st.data.times[0].notice_hours : 0;
      if (n > 0) kids.push(make(doc, "p", "note", "Booking closes " + n + (n === 1 ? " hour" : " hours") + " before the start."));
    } else {
      kids.push(make(doc, "p", "note", "No times this month."));
    }
    view.replaceChildren(...kids);
  }

  // getTypes asks the plugin for the ticket types (and a signed token), once
  // per token life.
  async function getTypes() {
    if (token && env.now() - issued < TOKEN_RENEW_MS) return true;
    try {
      const r = await env.fetch(tokenApi + "?event=" + encodeURIComponent(entry), { headers: { Accept: "application/json" } });
      if (!r.ok) return false;
      const body = await r.json();
      if (!body || typeof body.token !== "string" || !body.token || !Array.isArray(body.types)) return false;
      token = body.token;
      issued = env.now();
      types = body.types;
      return true;
    } catch (e) {
      return false;
    }
  }

  function focusOn(el) {
    if (el.focus) el.focus();
  }

  // choose keeps the picked time and opens the party step.
  async function choose(t) {
    st.time = { slot: t.id, time: t.time, day: st.day, places_left: t.places_left, whole_ok: !!t.whole_ok, min_party: t.min_party, max_party: t.max_party, types: t.types, minutes: t.minutes };
    render();
    live.textContent = t.places_left + (t.places_left === 1 ? " place" : " places") + " left at " + t.time;
    const mine = ++seat;
    const ok = await getTypes();
    if (mine !== seat) return;
    if (!ok) {
      live.textContent = LATER;
      return;
    }
    showParty(st.time);
  }

  // showParty is step 2: who is coming, the private option and the total.
  function showParty(time) {
    const mine = seat;
    const own = types.filter((x) => time.types == null || time.types.includes(x.id));
    const whole = time.whole_ok ? own.find((x) => x.whole_slot) : null;
    const rows = own.filter((x) => !x.whole_slot);
    const qty = {};
    let priv = false;
    let quoteOK = false;
    let quoteSeq = 0;
    const per = (x) => Math.max(x.seats_each || 1, 1);
    const tickets = () => rows.reduce((n, x) => n + (qty[x.id] || 0), 0);
    const places = () => rows.reduce((n, x) => n + (qty[x.id] || 0) * per(x), 0);
    const cart = () => (priv ? [{ type: whole.id, qty: 1 }] : rows.filter((x) => qty[x.id] > 0).map((x) => ({ type: x.id, qty: qty[x.id] })));

    const heading = make(doc, "h3", "", "Who is coming  " + shortDate(time.day) + " \u00b7 " + time.time);
    heading.tabIndex = -1;
    const ctl = {};
    const kids = [heading];
    for (const x of rows) {
      qty[x.id] = 0;
      const count = make(doc, "output", "count", "0");
      count.setAttribute("aria-live", "off");
      const minus = button(doc, "minus", "-", "Fewer " + x.name, () => bump(x, -1));
      const plus = button(doc, "plus", "+", "More " + x.name, () => bump(x, 1));
      ctl[x.id] = { count, minus, plus };
      const row = make(doc, "div", "row type");
      row.append(make(doc, "span", "name", x.name), make(doc, "span", "price", x.price || ""), minus, count, plus);
      kids.push(row);
    }
    const left = make(doc, "p", "left-line");
    kids.push(left);
    let toggle = null;
    if (whole) {
      toggle = button(doc, "private", "Book privately", "", () => {
        priv = !priv;
        refresh();
        requote();
      });
      const line = make(doc, "p", "private-line", "Make it private: book the whole " + time.time + " time for your group, up to " + time.places_left + " people: " + (whole.price || "") + ".");
      kids.push(line, toggle);
    }
    const total = make(doc, "p", "totals");
    const problem = make(doc, "p", "problem");
    const go = button(doc, "continue", "Continue", "", () => {
      if (env.onContinue) env.onContinue({ time, cart: cart(), types: own, token, issued });
    });
    go.disabled = true;
    kids.push(total, problem, go);
    party.replaceChildren(...kids);
    focusOn(heading);

    function say() {
      const n = priv ? time.places_left : places();
      live.textContent = n + " of the " + time.places_left + " places left.";
    }

    function refresh() {
      for (const x of rows) {
        const c = ctl[x.id];
        c.count.textContent = String(qty[x.id]);
        c.minus.disabled = priv || qty[x.id] < 1;
        c.plus.disabled = priv || places() + per(x) > time.places_left || tickets() >= time.max_party;
      }
      if (toggle) toggle.setAttribute("aria-pressed", priv ? "true" : "false");
      left.textContent = (priv ? time.places_left : places()) + " of the " + time.places_left + " places left.";
      const n = priv ? 1 : tickets();
      go.disabled = !(quoteOK && n >= (priv ? 1 : time.min_party));
    }

    function bump(x, by) {
      qty[x.id] = Math.max(0, qty[x.id] + by);
      refresh();
      say();
      requote();
    }

    function fail(text) {
      quoteOK = false;
      total.textContent = "";
      problem.textContent = text;
      refresh();
    }

    // requote asks for the totals; only the server's display text is shown.
    function requote() {
      const my = ++quoteSeq;
      quoteOK = false;
      total.textContent = "";
      problem.textContent = "";
      refresh();
      if (!cart().length || !quoteApi) return;
      env.delay(async () => {
        if (my !== quoteSeq || mine !== seat) return;
        let r = null;
        let body = null;
        try {
          r = await env.fetch(quoteApi, {
            method: "POST",
            headers: { "Content-Type": "application/json", Accept: "application/json" },
            body: JSON.stringify({ event: entry, slot: time.slot, items: cart(), coupon: "" }),
          });
          body = await r.json();
        } catch (e) { /* handled below */ }
        if (my !== quoteSeq || mine !== seat) return;
        if (r && r.status === 200 && body && body.ok === true && body.display) {
          quoteOK = true;
          total.textContent = "Total " + body.display.total;
          refresh();
        } else if (r && r.status === 409) {
          const e = body && body.error;
          fail(e === "slot_full" ? FULL_NOW : e === "slot_closed" ? CLOSED_NOW : e === "party" ? "Choose between " + time.min_party + " and " + time.max_party + " tickets." : LATER);
        } else {
          fail(LATER);
        }
      }, QUOTE_MS);
    }

    refresh();
  }

  load(st.y, st.m, "");
  return { live, view, party, state: st, load };
}

if (typeof document !== "undefined") {
  const env = {
    doc: document,
    fetch: (u, o) => fetch(u, o),
    now: () => Date.now(),
    delay: (fn, ms) => setTimeout(fn, ms),
    go: (u) => location.assign(u),
  };
  for (const box of document.querySelectorAll(".hm-event-tickets_book-time")) mount(box, env);
}

if (typeof module !== "undefined") module.exports = { LATER, NONE, FULL_NOW, CLOSED_NOW, swapRoute, monthSpan, dayLabel, longDate, duration, safePath, mount };
