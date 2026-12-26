// Book a time: the island of the Book a time widget. It asks the plugin's
// slots route for the days and times of one entry (places only, no buyer
// data), shows a month of days and the times of the chosen day, and keeps the
// choice for the next steps. Text is set with textContent only.
"use strict";

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const LATER = "Could not load the times. Try again later.";
const HOLDS = "Too many open bookings for this email. Finish or wait a few minutes.";
const CLIENT_HOLDS = "Too many open bookings from your connection. Finish or wait a few minutes.";
const BUSY = "This event is taking many bookings right now. Try again in a few minutes.";
const LOADING = "Loading times.";
const UPDATING = "Updating the total.";
const NONE = "No times to book right now.";
const FULL_NOW = "This time is full now. Pick another time.";
const CLOSED_NOW = "This time is no longer open.";

// The route drops a post whose token is younger than 3 seconds or older than
// ten minutes; the token is renewed before that. Totals are asked for once the buyer
// stops clicking.
const TOKEN_MIN_MS = 3100;
const TOKEN_RENEW_MS = 8 * 60 * 1000;
const QUOTE_MS = 400;

const CHECK = "Please check the highlighted fields.";
const CLOSED = "Booking is closed.";
const COUPON_BAD = "This coupon code is not valid.";
const CHANGED = "Prices changed. Please check the total and try again.";
const NO_PAY = "Online payment is not available yet.";
const PAYING = "Taking you to the payment page...";

// The only pages the browser is sent to for payment: https, no login part, no
// port, one of the providers' checkout hosts. The server checks the same list.
const PAY_HOSTS = ["checkout.stripe.com", "www.paypal.com", "www.sandbox.paypal.com"];
const PAY_LABELS = { stripe: "Pay with Stripe", paypal: "Pay with PayPal" };

function redirectOK(raw) {
  if (typeof raw !== "string" || raw.length > 2048 || !raw.startsWith("https:")) return false;
  let u;
  try { u = new URL(raw); } catch (e) { return false; }
  return u.protocol === "https:" && !u.username && !u.password && u.port === "" && u.host === u.hostname && PAY_HOSTS.includes(u.hostname);
}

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
  const details = make(doc, "div", "details");
  const list = box.querySelector(".times-list");
  const note = box.querySelector(".note");
  if (list) list.hidden = true;
  if (note) note.hidden = true;
  box.append(view, party, details, live);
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
  let tokenCurrency = "";
  let fields = [];
  let providers = [];
  let refs = {}; // the controls of the last render that keep focus after a pick

  async function load(y, m, day, msg, keep) {
    const mine = ++seq;
    const span = monthSpan(y, m);
    const url = api + "/" + encodeURIComponent(entry) + "?from=" + span.from + "&to=" + span.to + (day ? "&day=" + day : "");
    live.textContent = LOADING;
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
    party.hidden = false;
    party.replaceChildren();
    details.replaceChildren();
    view.hidden = false;
    render();
    live.textContent = msg || (st.day ? "Times for " + longDate(st.day) + " loaded" : "No times this month");
    if (msg) focusOn(view.querySelector(".step"));
    else if (keep) focusOn(refs[keep] && !refs[keep].disabled ? refs[keep] : refs.step); // the pressed control was replaced
  }

  function dayButtons() {
    const info = {};
    for (const d of st.data.days) info[d.date] = d;
    const total = new Date(Date.UTC(st.y, st.m, 0)).getUTCDate();
    const first = parts(st.y + "-" + pad(st.m) + "-01").wd;
    const cells = DAYS.map((d) => {
      const h = make(doc, "span", "dow", d[0]);
      h.setAttribute("aria-hidden", "true");
      return h;
    });
    for (let i = 0; i < first; i++) cells.push(make(doc, "span", "pad"));
    for (let n = 1; n <= total; n++) {
      const date = st.y + "-" + pad(st.m) + "-" + pad(n);
      const i = info[date];
      const b = button(doc, "day" + (i && i.status === "few" ? " few" : ""), "", dayLabel(date, i), () => load(st.y, st.m, date, "", "day"));
      b.append(make(doc, "span", "num", String(n)));
      if (i && i.status !== "open") b.append(make(doc, "span", "state", i.status === "few" ? "few left" : "full"));
      b.disabled = !i;
      b.setAttribute("aria-pressed", date === st.day ? "true" : "false");
      if (date === st.day) refs.day = b;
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
    const prev = button(doc, "prev", "<", "Previous month", () => load(st.m === 1 ? st.y - 1 : st.y, st.m === 1 ? 12 : st.m - 1, "", "", "prev"));
    const next = button(doc, "next", ">", "Next month", () => load(st.m === 12 ? st.y + 1 : st.y, st.m === 12 ? 1 : st.m + 1, "", "", "next"));
    prev.disabled = st.y * 12 + st.m <= base.y * 12 + base.m;
    nav.append(prev, make(doc, "strong", "month", MONTHS[st.m - 1] + " " + st.y), next);
    const heading = make(doc, "h3", "step", (box.getAttribute("data-heading") || "").trim() || "Pick a day");
    heading.tabIndex = -1;
    refs = { step: heading, prev, next };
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

  // getToken asks the plugin for a signed token, the ticket types, the
  // questions and the payment providers, once per token life.
  async function getToken() {
    if (token && env.now() - issued < TOKEN_RENEW_MS) return true;
    try {
      const r = await env.fetch(tokenApi + "?event=" + encodeURIComponent(entry), { cache: "no-store", headers: { Accept: "application/json" } });
      if (!r.ok) return false;
      const body = await r.json();
      if (!body || typeof body.token !== "string" || !body.token || !Array.isArray(body.types)) return false;
      token = body.token;
      issued = env.now();
      types = body.types;
      tokenCurrency = typeof body.currency === "string" ? body.currency : "";
      fields = Array.isArray(body.fields) ? body.fields : [];
      providers = Array.isArray(body.providers) ? body.providers.filter((x) => typeof x === "string") : [];
      return true;
    } catch (e) {
      return false;
    }
  }

  // ensureToken has a token that is old enough and not about to expire.
  async function ensureToken() {
    if (!(await getToken())) return false;
    const wait = TOKEN_MIN_MS - (env.now() - issued);
    if (wait > 0) await new Promise((resolve) => env.delay(resolve, wait));
    return true;
  }

  function focusOn(el) {
    if (el && el.focus) el.focus();
  }

  // choose keeps the picked time and opens the party step.
  async function choose(t) {
    st.time = { slot: t.id, time: t.time, day: st.day, places_left: t.places_left, whole_ok: !!t.whole_ok, min_party: t.min_party, max_party: t.max_party, types: t.types, minutes: t.minutes };
    render();
    live.textContent = t.places_left + (t.places_left === 1 ? " place" : " places") + " left at " + t.time;
    const mine = ++seat;
    const ok = await getToken();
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
    const open = (x) => !x.sale_state || x.sale_state === "on";
    const whole = time.whole_ok ? own.find((x) => x.whole_slot && open(x)) : null;
    const shown = own.filter((x) => !x.whole_slot);
    const rows = shown.filter(open);
    const qty = {};
    let priv = false;
    let quoteOK = false;
    let quoteSeq = 0;
    let onDetails = false;
    const per = (x) => Math.max(x.seats_each || 1, 1);
    const tickets = () => rows.reduce((n, x) => n + (qty[x.id] || 0), 0);
    const places = () => rows.reduce((n, x) => n + (qty[x.id] || 0) * per(x), 0);
    const cart = () => (priv ? [{ type: whole.id, qty: 1 }] : rows.filter((x) => qty[x.id] > 0).map((x) => ({ type: x.id, qty: qty[x.id] })));

    const heading = make(doc, "h3", "step", "Who is coming  " + shortDate(time.day) + " \u00b7 " + time.time);
    heading.tabIndex = -1;
    const ctl = {};
    const priceEls = {};
    const kids = [heading];
    for (const x of shown) {
      if (!open(x)) {
        // outside its sale window: no stepper, the server's text says when it opens or that it closed
        const closed = make(doc, "div", "row type");
        closed.append(make(doc, "span", "name", x.name), make(doc, "span", "sale", x.sale_text || ""));
        kids.push(closed);
        continue;
      }
      qty[x.id] = 0;
      const count = make(doc, "output", "count", "0");
      count.setAttribute("aria-live", "off");
      const minus = button(doc, "minus", "-", "Fewer " + x.name, () => bump(x, -1));
      const plus = button(doc, "plus", "+", "More " + x.name, () => bump(x, 1));
      ctl[x.id] = { count, minus, plus };
      const row = make(doc, "div", "row type");
      priceEls[x.id] = make(doc, "span", "price", x.price || "");
      row.append(make(doc, "span", "name", x.name), priceEls[x.id], minus, count, plus);
      kids.push(row);
    }
    const left = make(doc, "p", "left-line");
    left.setAttribute("aria-live", "polite");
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
    total.setAttribute("role", "status");
    const problem = make(doc, "p", "problem");
    problem.setAttribute("role", "alert");
    const go = button(doc, "continue", "Continue", "", () => showDetails());
    go.disabled = true;
    kids.push(total, problem, go);
    party.replaceChildren(...kids);
    focusOn(heading);

    const placesLine = () => (priv ? time.places_left : places()) + " of the " + time.places_left + " places left.";

    function say() {
      live.textContent = placesLine();
    }

    function refresh() {
      for (const x of rows) {
        const c = ctl[x.id];
        c.count.textContent = String(qty[x.id]);
        limit(c.minus, priv || qty[x.id] < 1);
        limit(c.plus, priv || places() + per(x) > time.places_left || tickets() >= time.max_party);
      }
      if (toggle) toggle.setAttribute("aria-pressed", priv ? "true" : "false");
      left.textContent = placesLine();
      const n = priv ? 1 : tickets();
      go.disabled = !(quoteOK && n >= (priv ? 1 : time.min_party));
    }

    // limit switches a stepper off. A stepper that has focus is only marked
    // aria-disabled, so focus is not dropped to the page; a click on it does nothing.
    function limit(b, on) {
      if (on && doc.activeElement === b) {
        b.disabled = false;
        b.setAttribute("aria-disabled", "true");
        return;
      }
      b.disabled = on;
      if (on) b.setAttribute("aria-disabled", "true");
      else b.removeAttribute("aria-disabled");
    }

    function bump(x, by) {
      const c = ctl[x.id];
      if ((by > 0 ? c.plus : c.minus).getAttribute("aria-disabled") === "true") return;
      qty[x.id] = Math.max(0, qty[x.id] + by);
      refresh();
      say();
      requote();
    }

    function fail(text) {
      quoteOK = false;
      total.textContent = "";
      problem.textContent = text;
      live.textContent = text;
      refresh();
    }

    // repriceRows reads the ticket types again when the quote is in another
    // currency than the row prices were (the settings changed after the token was read).
    async function repriceRows() {
      token = "";
      if (!(await getToken()) || mine !== seat) return;
      for (const x of types) if (priceEls[x.id]) priceEls[x.id].textContent = x.price || "";
    }

    // requote asks for the totals; only the server's display text is shown.
    let couponInput = null;
    const priced = () => (priv ? whole.price_cents > 0 : rows.some((x) => qty[x.id] > 0 && x.price_cents > 0));

    function requote() {
      const my = ++quoteSeq;
      quoteOK = false;
      total.textContent = "";
      problem.textContent = "";
      refresh();
      if (!cart().length || !quoteApi) return;
      live.textContent = UPDATING;
      env.delay(async () => {
        if (my !== quoteSeq || mine !== seat) return;
        let r = null;
        let body = null;
        try {
          r = await env.fetch(quoteApi, {
            method: "POST",
            headers: { "Content-Type": "application/json", Accept: "application/json" },
            body: JSON.stringify({ event: entry, slot: time.slot, items: cart(), coupon: couponInput ? couponInput.value.trim() : "" }),
          });
          body = await r.json();
        } catch (e) { /* handled below */ }
        if (my !== quoteSeq || mine !== seat) return;
        if (r && r.status === 200 && body && body.ok === true && body.display) {
          quoteOK = true;
          total.textContent = "Total " + body.display.total;
          if (tokenCurrency && body.quote && body.quote.currency && body.quote.currency !== tokenCurrency) repriceRows();
          problem.textContent = couponInput && couponInput.value.trim() && body.coupon_ok === false ? COUPON_BAD : "";
          live.textContent = (onDetails ? "" : placesLine() + " ") + total.textContent + (problem.textContent ? ". " + problem.textContent : "");
          refresh();
        } else if (r && r.status === 409) {
          const e = body && body.error;
          fail(e === "slot_full" ? FULL_NOW : e === "slot_closed" ? CLOSED_NOW : e === "party" ? "Choose between " + time.min_party + " and " + time.max_party + " tickets." : LATER);
        } else {
          fail(LATER);
        }
      }, QUOTE_MS);
    }

    // showDetails is step 3: who the booking is for, then pay or book.
    function showDetails() {
      const heading = make(doc, "h3", "step", "Your details");
      heading.tabIndex = -1;
      const inputs = {};
      const errors = new Map(); // input -> the text under it that says what is wrong
      const wrap = (id, text, input, required) => {
        const w = make(doc, "div", "field");
        const label = make(doc, "label", "", text + (required ? " (required)" : ""));
        label.htmlFor = id;
        input.id = id;
        if (required) input.setAttribute("aria-required", "true");
        const err = make(doc, "p", "error");
        err.id = id + "-err";
        err.hidden = true;
        errors.set(input, err);
        w.append(label, input, err);
        return w;
      };
      const nameInput = make(doc, "input");
      nameInput.name = "name";
      nameInput.maxLength = 80;
      nameInput.setAttribute("autocomplete", "name");
      const emailInput = make(doc, "input");
      emailInput.name = "email";
      emailInput.type = "email";
      emailInput.maxLength = 254;
      emailInput.setAttribute("autocomplete", "email");
      const kids2 = [heading, wrap("hm-book-name", "Name", nameInput, true), wrap("hm-book-email", "Email", emailInput, true)];
      for (const f of fields) {
        let input;
        if (f.kind === "select") {
          input = make(doc, "select");
          input.append(make(doc, "option", "", ""));
          for (const o of f.options || []) {
            const opt = make(doc, "option", "", o);
            opt.value = o;
            input.append(opt);
          }
        } else {
          input = make(doc, "input");
          input.type = f.kind === "checkbox" ? "checkbox" : "text";
          if (f.kind !== "checkbox") input.maxLength = 200;
        }
        input.name = f.key;
        inputs[f.key] = input;
        kids2.push(wrap("hm-book-" + f.key, f.label, input, f.required));
      }
      const paid = priced();
      if (paid) {
        couponInput = make(doc, "input");
        couponInput.name = "coupon";
        couponInput.maxLength = 32;
        couponInput.setAttribute("autocomplete", "off");
        couponInput.addEventListener("input", requote);
        kids2.push(wrap("hm-book-coupon", "Promo code", couponInput, false));
      }
      // The honeypot: people never see it, scripts that fill every field do.
      const trapWrap = make(doc, "div", "trap");
      trapWrap.setAttribute("aria-hidden", "true");
      const trap = make(doc, "input");
      trap.type = "text";
      trap.name = "website";
      trap.tabIndex = -1;
      trap.setAttribute("autocomplete", "off");
      trapWrap.append(trap);
      const act = make(doc, "div", "row");
      const back = button(doc, "back", "Back", "", () => {
        details.replaceChildren();
        onDetails = false;
        left.hidden = false;
        view.hidden = false;
        party.hidden = false;
        party.replaceChildren(...kids);
        focusOn(heading0());
      });
      const heading0 = () => party.querySelector(".step");
      let busy = false;
      const buttons = [];
      const setBusy = (on) => {
        busy = on;
        for (const x of buttons) x.disabled = on;
      };
      if (paid) {
        const list = providers.filter((x) => PAY_LABELS[x]);
        if (!list.length) act.append(make(doc, "p", "note", NO_PAY));
        for (const x of list) buttons.push(button(doc, "pay", PAY_LABELS[x], "", () => send(x)));
      } else {
        buttons.push(button(doc, "pay", "Book", "", () => send("")));
      }
      act.append(back, ...buttons);
      kids2.push(trapWrap, paid ? make(doc, "p", "note", "Your places are held for a few minutes while you pay.") : make(doc, "p", "note", ""), total, problem, act);
      view.hidden = true;
      party.hidden = true;
      onDetails = true;
      left.hidden = true;
      live.textContent = "";
      details.replaceChildren(...kids2);
      focusOn(heading);

      function answers() {
        const out = {};
        for (const f of fields) {
          const i = inputs[f.key];
          out[f.key] = f.kind === "checkbox" ? (i.checked ? "yes" : "") : String(i.value || "").trim();
        }
        return out;
      }

      // invalid marks the missing name, email and required answers.
      function invalid() {
        const bad = [];
        if (!nameInput.value.trim()) bad.push(nameInput);
        const mail = emailInput.value.trim();
        if (!mail || !mail.includes("@")) bad.push(emailInput);
        const a = answers();
        for (const f of fields) if (f.required && !a[f.key]) bad.push(inputs[f.key]);
        for (const i of [nameInput, emailInput, ...Object.values(inputs)]) {
          const on = bad.includes(i);
          i.className = on ? "invalid" : "";
          i.setAttribute("aria-invalid", on ? "true" : "false");
          const err = errors.get(i);
          if (!err) continue;
          err.textContent = on ? (i === nameInput ? "Enter your name." : i === emailInput ? "Enter an email address, for example name@example.com." : "This field is required.") : "";
          err.hidden = !on;
          if (on) i.setAttribute("aria-describedby", err.id);
          else i.removeAttribute("aria-describedby");
        }
        if (bad.length) focusOn(bad[0]);
        return bad.length > 0;
      }

      // buildPayload is the body of the post. There is no price in it.
      function buildPayload(provider) {
        const out = { event: entry, slot: time.slot, items: cart(), name: nameInput.value.trim(), email: emailInput.value.trim(), answers: answers() };
        if (provider) {
          out.coupon = couponInput ? couponInput.value.trim() : "";
          out.provider = provider;
        }
        out.token = token;
        out.website = String(trap.value || "");
        return out;
      }

      // refused puts the buyer back at the times, reloaded, with the reason.
      function refused(text) {
        token = "";
        load(st.y, st.m, st.day, text);
      }

      async function send(provider) {
        if (invalid()) {
          live.textContent = CHECK;
          return;
        }
        const api = provider ? swapRoute(safePath(box.getAttribute("data-api")), "checkout") : safePath(box.getAttribute("data-api"));
        setBusy(true);
        live.textContent = "";
        let leaving = false;
        try {
          if (!api || !(await ensureToken())) {
            live.textContent = LATER;
            return;
          }
          const r = await env.fetch(api, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(buildPayload(provider)) });
          let body = null;
          try { body = await r.json(); } catch (e) { /* not JSON */ }
          const err = body && body.error;
          if (r.status === 200 && body && body.ok === true) {
            if (typeof body.redirect === "string") {
              if (redirectOK(body.redirect)) {
                leaving = true;
                live.textContent = PAYING;
                env.go(body.redirect);
              } else {
                live.textContent = LATER;
              }
            } else {
              confirmed(body);
            }
          } else if (r.status === 409 && (err === "coupon" || err === "changed")) {
            token = "";
            live.textContent = err === "coupon" ? COUPON_BAD : CHANGED;
            requote();
          } else if (r.status === 409) {
            refused(err === "slot_closed" ? CLOSED_NOW : err === "party" ? "Choose between " + time.min_party + " and " + time.max_party + " tickets." : err === "slot_required" ? "Pick a time first." : FULL_NOW);
          } else if (r.status === 404) {
            live.textContent = CLOSED;
          } else if (r.status === 429 && err === "holds") {
            live.textContent = HOLDS;
          } else if (r.status === 429 && err === "client_holds") {
            live.textContent = CLIENT_HOLDS;
          } else if (r.status === 429 && err === "busy") {
            live.textContent = BUSY;
          } else {
            live.textContent = r.status === 400 || r.status === 422 ? CHECK : LATER;
          }
        } catch (e) {
          live.textContent = LATER;
        } finally {
          if (leaving) env.delay(() => setBusy(false), 15000);
          else if (busy) setBusy(false);
        }
      }

      // confirmed is the end of a free booking.
      function confirmed(body) {
        const meet = st.data.meeting_point;
        const guests = priv ? "private booking" : tickets() + (tickets() === 1 ? " guest" : " guests");
        const h1 = doc.querySelector ? doc.querySelector("h1") : null;
        const title = h1 && h1.textContent ? h1.textContent.trim() + " \u00b7 " : "";
        const done = make(doc, "h3", "step", "You're booked.");
        done.tabIndex = -1;
        const out = [done, make(doc, "p", "summary", title + longDate(time.day) + ", " + time.time + " \u00b7 " + guests)];
        if (meet) {
          const where = [meet.name, meet.address].filter(Boolean).join(", ");
          if (where) out.push(make(doc, "p", "meet", "Meet at " + where + "."));
          if (meet.directions) out.push(make(doc, "p", "directions", meet.directions));
        }
        const paths = Array.isArray(body.tickets) ? body.tickets.map(safePath).filter(Boolean) : [];
        const links = make(doc, "ul", "links");
        const link = (text, href) => {
          const li = make(doc, "li");
          const a = make(doc, "a", "", text);
          a.setAttribute("href", href);
          li.append(a);
          links.append(li);
        };
        if (meet && typeof meet.map_url === "string" && meet.map_url.startsWith("https:")) link("Open in maps", meet.map_url);
        if (paths.length) link("Add to calendar", paths[0] + "/event.ics");
        paths.forEach((x, n) => link(paths.length > 1 ? "Ticket " + (n + 1) : "Ticket", x));
        out.push(links);
        details.replaceChildren(...out);
        live.textContent = "You're booked.";
        focusOn(done);
      }
    }

    refresh();
  }

  load(st.y, st.m, "");
  return { live, view, party, details, state: st, load };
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

if (typeof module !== "undefined") module.exports = { CHECK, CLOSED, COUPON_BAD, CHANGED, NO_PAY, PAYING, redirectOK, LATER, HOLDS, CLIENT_HOLDS, BUSY, LOADING, UPDATING, NONE, FULL_NOW, CLOSED_NOW, swapRoute, monthSpan, dayLabel, longDate, duration, safePath, mount };
