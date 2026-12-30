// Class booking admin page: the Front desk tab (today's classes, the roster,
// check-in, no-show, walk-ins, desk payments and cancels). It is loaded after
// app.js and uses its helpers. Text is set with textContent or value, never as
// markup; the sandboxed page has no dialogs, so destructive buttons arm on the
// first click (confirmButton).

const DESK_STRINGS = {
  title: "Front desk", today: "today", noSessions: "Nothing on this day.", cancelledTag: "cancelled",
  waitlist: "waitlist", none: "no instructor yet", backToDay: "< Back to the day", pays: "Pays with", firstClass: "1st class", attendees: "Attendees", register: "Register", present: "In", late: "Late", absent: "No", walkins: "Walk-ins from the register",
  checkIn: "Check in", checkedIn: "Checked in", noShow: "No-show", noShowTag: "No-show", noShowWait: "Available once the class has started", checkInWait: "Available on the day of the class",
  paidAtDesk: "Paid at desk", paidArmed: "Confirm paid", paidHint: "Click Confirm paid to record the payment at the desk.",
  cash: "Cash", card: "Card",
  walkinProduct: "Pays at the desk with", walkinProductHint: "Used only when the client pays at the desk.",
  walkin: "+ Walk-in", walkinTitle: "Add a walk-in", search: "Search", searchHint: "Name or email", noMatch: "Nobody matches. Add them below.",
  newCustomer: "New customer", name: "Name", email: "Email", phone: "Phone (optional)", addAndBook: "Add and book", close: "Close",
  full: "This class is full.", addAnyway: "Add anyway", addAnywayArmed: "Confirm add anyway",
  addAnywayHint: "Click Confirm add anyway: the class goes over its capacity. This is recorded.",
  walkinAdded: "Added to the class.", walkinAlready: "Already on the class.",
  cancelBooking: "Cancel booking", cancelBookingArmed: "Confirm cancel",
  cancelBookingHint: "Click Confirm cancel: the customer is emailed and a place frees up.",
  waive: "Waive late cancel", marked: "Saved.", paidDone: "Payment recorded.", bookingCancelled: "Booking cancelled.",
  cover: "Cover instructor", empty: "Nobody is booked yet.",
};

const desk = { day: "", busy: false };

// deskCall answers {status, data} and never throws, for the answers the page
// reads by status (a full class is a 409 with full: true).
async function deskCall(method, path, body, query) {
  const res = await hatamoto.route(method, path, body ?? null, query);
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  return { status: res.status, data };
}

// deskRun runs one action with the panel locked, so a double click is one request.
async function deskRun(fn) {
  if (desk.busy) return undefined;
  desk.busy = true;
  $("#panel-desk").classList.add("cb-busy");
  try { return await run(fn); } finally {
    desk.busy = false;
    $("#panel-desk").classList.remove("cb-busy");
  }
}

// sessionLine is "18:00 Reformer Strength . Studio 1 . Maya . 12/12 . waitlist 3".
// A desk day has no class and no instructor: "08:00 Desk day . Hot desks . 2/24 . waitlist 0".
function sessionLine(s) {
  const parts = [`${s.start} ${s.class_name}`, s.room_name];
  if (s.kind !== "day") parts.push(s.instructor_name || DESK_STRINGS.none);
  parts.push(`${s.booked}/${s.capacity}`, `${DESK_STRINGS.waitlist} ${s.waitlist}`);
  if (s.status === "cancelled") parts.push(DESK_STRINGS.cancelledTag);
  return parts.join(" \u00b7 ");
}

async function openDesk(day) {
  if (day !== undefined) desk.day = day;
  const box = $("#panel-desk");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/today", null, desk.day ? { day: desk.day } : undefined);
  const nav = el("div", { className: "cb-row" },
    el("strong", { textContent: niceDay(out.day) }),
    button("<", () => run(() => openDesk(out.prev)), { title: "Day before" }),
    button(DESK_STRINGS.today, () => run(() => openDesk(""))),
    button(">", () => run(() => openDesk(out.next)), { title: "Day after" }));
  const list = el("div", { className: "cb-desk" });
  for (const s of out.sessions) {
    list.append(el("div", { className: "cb-row" }, button(sessionLine(s), () => run(() => openRoster(s.id)), { className: `cb-link${s.status === "cancelled" ? " cb-cancelled" : ""}` })));
  }
  if (!out.sessions.length) list.append(p(DESK_STRINGS.noSessions, "cb-muted"));
  box.replaceChildren(el("h2", { textContent: DESK_STRINGS.title }), nav, list);
}

async function openRoster(id) {
  const box = $("#panel-desk");
  const out = await api("GET", `/admin/sessions/${id}/roster`);
  const s = out.session;
  const started = new Date(s.starts_at) <= new Date();
  const head = el("tr", {}, el("th", { textContent: out.label_customer }), el("th", { textContent: DESK_STRINGS.pays }), el("th"));
  const body = el("tbody");
  for (const r of out.rows) body.append(rosterRow(id, r, started, s, s.date === out.today));
  const table = out.rows.length
    ? el("table", { className: "cb-roster" }, el("thead", {}, head), body)
    : p(DESK_STRINGS.empty, "cb-muted");
  const walkins = (out.walkins || []).length
    ? p(DESK_STRINGS.walkins + ": " + out.walkins.map((w) => `${w.name} (${registerMarkText(w.mark)})`).join(", "), "cb-muted")
    : null;
  const formBox = el("div");
  const actions = el("div", { className: "cb-row" },
    button(DESK_STRINGS.walkin, () => formBox.replaceChildren(walkinForm(id, formBox, out.desk_products || [], out.desk_default || 0)), { className: "cb-primary", disabled: s.status !== "scheduled" }),
    ...(s.status === "scheduled" ? [confirmButton(STRINGS.cancelSession, STRINGS.cancelSessionArmed, STRINGS.cancelSessionHint, () => deskRun(async () => {
      const done = await api("POST", `/admin/sessions/${id}/cancel`, {});
      state.tt = null;
      await openRoster(id);
      say(done.cancelled ? cancelledText(done) : STRINGS.sessionCancelled);
    }))] : []),
    button(DESK_STRINGS.cover, () => run(() => openSession(id)), { disabled: s.status !== "scheduled" }));
  box.replaceChildren(button(DESK_STRINGS.backToDay, () => run(() => openDesk(s.date))),
    el("h2", { textContent: `${niceDay(s.date)} ${sessionLine(s)}` }), table, ...(walkins ? [walkins] : []), actions, formBox);
}

// afterAction reloads the roster and says what happened.
async function afterAction(id, msg) {
  await openRoster(id);
  say(msg);
}

// registerMarkText is the word of a register mark.
function registerMarkText(mark) {
  return DESK_STRINGS[mark] || mark;
}

function rosterRow(sessionId, r, started, s, isToday) {
  const who = el("td", {}, el("div", { textContent: r.name || "-" }), el("small", { className: "cb-muted", textContent: r.email }));
  if (r.attendees) who.append(el("div", {}, el("small", { textContent: DESK_STRINGS.attendees + ": " + r.attendees })));
  if (r.register && r.register.length) {
    const marks = r.register.map((m) => (m.name ? m.name + " " : "") + registerMarkText(m.mark)).join(", ");
    who.append(el("div", {}, el("small", { textContent: DESK_STRINGS.register + ": " + marks })));
  }
  if (r.first_class) who.append(" ", el("span", { className: "cb-tag", textContent: DESK_STRINGS.firstClass }));
  const acts = el("td", { className: "cb-actions" });
  const post = (path, body, msg) => deskRun(async () => {
    await api("POST", `/admin/bookings/${r.booking_id}/${path}`, body);
    await afterAction(sessionId, msg);
  });
  const owes = r.source === "desk" && !r.paid_method && (r.status === "booked" || r.status === "attended");
  if (owes) {
    const method = select([["cash", DESK_STRINGS.cash], ["card", DESK_STRINGS.card]], "cash");
    acts.append(method, confirmButton(DESK_STRINGS.paidAtDesk, DESK_STRINGS.paidArmed, DESK_STRINGS.paidHint,
      () => post("paid", { method: method.value }, DESK_STRINGS.paidDone)));
  }
  if (r.status === "attended") acts.append(el("span", { textContent: DESK_STRINGS.checkedIn }));
  if (r.status === "no_show") acts.append(el("span", { className: "cb-muted", textContent: DESK_STRINGS.noShowTag }));
  if (r.status === "booked" || r.status === "no_show") {
    acts.append(button(DESK_STRINGS.checkIn, () => post("checkin", {}, DESK_STRINGS.checkedIn),
      { disabled: !isToday, title: isToday ? "" : DESK_STRINGS.checkInWait }));
  }
  if (r.status === "booked") {
    acts.append(button(DESK_STRINGS.noShow, () => post("noshow", {}, DESK_STRINGS.marked),
      { disabled: !started, title: started ? "" : DESK_STRINGS.noShowWait }));
    const waive = el("input", { type: "checkbox" });
    acts.append(el("label", { className: "cb-waive" }, waive, ` ${DESK_STRINGS.waive}`),
      confirmButton(DESK_STRINGS.cancelBooking, DESK_STRINGS.cancelBookingArmed, DESK_STRINGS.cancelBookingHint,
        () => post("cancel", { waive: waive.checked }, DESK_STRINGS.bookingCancelled)));
  }
  return el("tr", {}, who, el("td", { textContent: r.pays_with }), acts);
}

// walkinForm finds a customer (or adds one) and books them onto the class.
function walkinForm(id, formBox, products, def) {
  const q = el("input", { type: "search", maxLength: 80, placeholder: DESK_STRINGS.searchHint });
  const results = el("div");
  const product = products.length
    ? select(products.map((x) => [x.id, `${x.name} \u00b7 ${x.currency} ${fromMinor(x.price_cents, x.currency)}`]), def || products[0].id)
    : null;
  const initial = product ? product.value : "";
  // product_id is sent only when staff changed the picker, so the server picks for the customer otherwise.
  const walkinBody = (customerId, extra) => ({ customer_id: customerId, ...(product && product.value !== initial ? { product_id: Number(product.value) } : {}), ...extra });
  const f = {
    name: el("input", { type: "text", maxLength: 120 }), email: el("input", { type: "email", maxLength: 254 }),
    phone: el("input", { type: "text", maxLength: 40 }),
  };
  const finish = (res, customerId) => {
    if (res.status === 200) {
      formBox.replaceChildren();
      return afterAction(id, res.data.already ? DESK_STRINGS.walkinAlready : DESK_STRINGS.walkinAdded);
    }
    if (res.status === 409 && res.data.full) {
      const note = p(DESK_STRINGS.full, "cb-notice cb-error");
      if (state.status.role === "owner") {
        note.append(" ", confirmButton(DESK_STRINGS.addAnyway, DESK_STRINGS.addAnywayArmed, DESK_STRINGS.addAnywayHint,
          () => deskRun(async () => finish(await deskCall("POST", `/admin/sessions/${id}/walkin`, walkinBody(customerId, { add_anyway: true })), customerId))));
      }
      results.replaceChildren(note);
      return undefined;
    }
    say(res.data.error || `HTTP ${res.status}`, true);
    return undefined;
  };
  const book = (customerId) => deskRun(async () => finish(await deskCall("POST", `/admin/sessions/${id}/walkin`, walkinBody(customerId)), customerId));
  const find = () => run(async () => {
    const out = await api("GET", "/admin/customers", null, { q: q.value.trim() });
    const rows = out.customers.map((c) => el("div", { className: "cb-row" },
      button(`${c.name || "-"} \u00b7 ${c.email}`, () => book(c.id), { className: "cb-link" })));
    results.replaceChildren(...(rows.length ? rows : [p(DESK_STRINGS.noMatch, "cb-muted")]));
  });
  const addNew = () => deskRun(async () => {
    const made = await api("POST", "/admin/customers", { name: f.name.value, email: f.email.value, phone: f.phone.value });
    await finish(await deskCall("POST", `/admin/sessions/${id}/walkin`, walkinBody(made.id)), made.id);
  });
  return el("div", { className: "cb-box" }, el("h2", { textContent: DESK_STRINGS.walkinTitle }),
    ...(product ? [labelled(DESK_STRINGS.walkinProduct, product), p(DESK_STRINGS.walkinProductHint, "cb-hint")] : []),
    el("form", { className: "cb-form", onsubmit: (e) => { e.preventDefault(); find(); } }, labelled(DESK_STRINGS.search, q), button(DESK_STRINGS.search, find, { className: "cb-primary" })),
    results,
    el("h3", { textContent: DESK_STRINGS.newCustomer }),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(DESK_STRINGS.name, f.name), labelled(DESK_STRINGS.email, f.email), labelled(DESK_STRINGS.phone, f.phone),
      button(DESK_STRINGS.addAndBook, addNew, { className: "cb-primary" })),
    button(DESK_STRINGS.close, () => formBox.replaceChildren()));
}

$("#tab-desk").addEventListener("click", () => showTab("desk"));
