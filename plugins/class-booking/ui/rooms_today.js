// Class booking admin page: the "Rooms today" tab. One day of every hourly
// room as a grid (hours across, rooms down) with its bookings and blocks,
// phone booking, block time, move, cancel and mark paid. It is loaded after
// app.js and uses its helpers. Text is set with textContent or value, never as
// markup. The server answers instants; times are shown in the site's time zone.

const TODAY_STRINGS = {
  title: "Rooms today", prev: "< Earlier", today: "Today", next: "Later >", none: "No hourly rooms yet. Turn one on in the Rooms tab.",
  phone: "Phone booking", block: "Block time", room: "Room", day: "Day", time: "Time", length: "Length (minutes)", pay: "Payment", payDesk: "At the desk", payLink: "Payment link",
  search: "Find a customer", find: "Find", noMatch: "No customer found.", newCustomer: "Or a new customer", name: "Name", email: "Email", phone2: "Phone",
  book: "Book", bookedOk: "Booked.", linkReady: "Held. Send this link to the customer to pay:", addAndBook: "Add and book",
  from: "From", to: "Until", note: "Note", blockAdd: "Block", blocked: "Time blocked.", blockDeleted: "Block removed.", blockDelete: "Remove block", blockDeleteArmed: "Confirm remove",
  blockDeleteHint: "Click Confirm remove: the room is free again.", close: "Close", outside: "Outside the grid hours",
  who: "Customer", when: "When", paidWith: "Paid with", status: "Status", price: "Price", notPaid: "not paid yet", paid: "paid",
  move: "Move", moveTo: "Move to", reprice: "Use the price of the new time (owner)", moved: "Booking moved.",
  cancelBooking: "Cancel booking", cancelArmed: "Confirm cancel", cancelHint: "Click Confirm cancel: the customer is emailed, and a card payment in time is refunded.",
  refundLate: "Refund even if it is late (owner)", cancelled: "Booking cancelled.", refunded: "The card is refunded.",
  markPaid: "Mark paid", cash: "Cash", card: "Card", paidOk: "Marked as paid.",
  held: "held", booked: "booked", attended: "attended", no_show: "no show",
};

const rt = { day: "", grid: null };

// localHM is "HH:MM" of an instant in the site's time zone; localDay its date.
function localHM(iso, tz) {
  return new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: tz });
}

function localDay(iso, tz) {
  return new Date(iso).toLocaleDateString("en-CA", { timeZone: tz });
}

function hmMinutes(hm) {
  const [h, m] = hm.split(":").map(Number);
  return h * 60 + m;
}

// zonedInstant is the RFC 3339 instant of a local day and HH:MM in a time zone.
function zonedInstant(day, hm, tz) {
  const [y, mo, d] = day.split("-").map(Number);
  const [h, mi] = hm.split(":").map(Number);
  const wall = Date.UTC(y, mo - 1, d, h, mi);
  const offset = (at) => {
    const parts = Object.fromEntries(new Intl.DateTimeFormat("en-GB", { timeZone: tz, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric" })
      .formatToParts(new Date(at)).map((x) => [x.type, Number(x.value)]));
    return Date.UTC(parts.year, parts.month - 1, parts.day, parts.hour, parts.minute) - Math.floor(at / 60000) * 60000;
  };
  let at = wall - offset(wall);
  at = wall - offset(at);
  return new Date(at).toISOString();
}

async function openRoomsToday(day) {
  if (day !== undefined) rt.day = day;
  const box = $("#panel-roomstoday");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  rt.grid = await api("GET", "/admin/rooms/grid", null, rt.day ? { day: rt.day } : undefined);
  rt.day = rt.grid.day;
  renderRoomsToday(box);
}

function reloadRoomsToday() { return openRoomsToday(rt.day); }

// gridRow is one room: a cell per hour; an item spans the hours it covers.
function gridRow(room, g, first, last, details) {
  const tz = g.timezone;
  const cols = last - first;
  const items = [...room.bookings.map((b) => ({ kind: "booking", b })), ...room.blocks.map((b) => ({ kind: "block", b }))].map((it) => {
    const s = localDay(it.b.starts_at, tz) < g.day ? 0 : hmMinutes(localHM(it.b.starts_at, tz));
    const e = localDay(it.b.ends_at, tz) > g.day ? 1440 : hmMinutes(localHM(it.b.ends_at, tz));
    return { ...it, s, e };
  }).sort((a, b) => a.s - b.s);
  const tr = el("tr", {}, el("th", { textContent: room.name, scope: "row" }));
  const outside = [];
  let col = 0;
  for (const it of items) {
    const from = Math.max(col, Math.floor(it.s / 60) - first);
    const to = Math.min(cols, Math.ceil(it.e / 60) - first);
    if (to <= from) { outside.push(it); continue; }
    for (; col < from; col++) tr.append(el("td"));
    tr.append(el("td", { colSpan: to - from }, itemButton(it, tz, details)));
    col = to;
  }
  for (; col < cols; col++) tr.append(el("td"));
  return { tr, outside };
}

function itemButton(it, tz, details) {
  const range = `${localHM(it.b.starts_at, tz)}-${localHM(it.b.ends_at, tz)}`;
  if (it.kind === "block") {
    const b = button(`${range} ${it.b.note || TODAY_STRINGS.block}`, () => details.replaceChildren(blockDetails(it.b, tz)), { className: "cb-slot cb-cancelled" });
    return b;
  }
  const b = button(`${it.b.customer_name || "-"} ${range}`, () => details.replaceChildren(bookingDetails(it.b, tz)), { className: "cb-slot" });
  if (it.b.status === "held") b.classList.add("cb-detached");
  return b;
}

function renderRoomsToday(box) {
  const g = rt.grid;
  const details = el("div");
  const first = Math.floor(hmMinutes(g.from) / 60);
  const last = Math.max(first + 1, Math.ceil(hmMinutes(g.to) / 60));
  const head = el("tr", {}, el("th"));
  for (let h = first; h < last; h++) head.append(el("th", { textContent: `${String(h).padStart(2, "0")}:00` }));
  const rows = g.rooms.map((r) => gridRow(r, g, first, last, details));
  const outside = rows.flatMap((r, i) => r.outside.map((it) => `${g.rooms[i].name}: ${it.kind === "block" ? (it.b.note || TODAY_STRINGS.block) : (it.b.customer_name || "-")} ${localHM(it.b.starts_at, g.timezone)}-${localHM(it.b.ends_at, g.timezone)}`));
  const formBox = el("div");
  const nav = el("div", { className: "cb-row" },
    button(TODAY_STRINGS.prev, () => run(() => openRoomsToday(g.prev))), button(TODAY_STRINGS.today, () => run(() => openRoomsToday(g.today))),
    button(TODAY_STRINGS.next, () => run(() => openRoomsToday(g.next))), el("strong", { textContent: niceDay(g.day) }),
    button(TODAY_STRINGS.phone, () => formBox.replaceChildren(phoneForm(g, formBox)), { className: "cb-primary" }),
    button(TODAY_STRINGS.block, () => formBox.replaceChildren(blockForm(g, formBox))));
  const table = g.rooms.length
    ? el("div", { className: "cb-scroll" }, el("table", { className: "cb-grid" }, el("thead", {}, head), el("tbody", {}, ...rows.map((r) => r.tr))))
    : p(TODAY_STRINGS.none, "cb-muted");
  box.replaceChildren(el("h2", { textContent: TODAY_STRINGS.title }), nav, table,
    ...(outside.length ? [el("h3", { textContent: TODAY_STRINGS.outside }), ...outside.map((t) => p(t))] : []), formBox, details);
}

function roomOptions(g) { return g.rooms.map((r) => [r.id, r.name]); }

function phoneForm(g, formBox) {
  const f = {
    room: select(roomOptions(g), g.rooms.length ? g.rooms[0].id : ""),
    day: el("input", { type: "date", value: g.day }), time: el("input", { type: "time", value: "10:00" }),
    length: el("input", { type: "number", min: 15, max: 1440, value: "60" }),
    pay: select([["desk", TODAY_STRINGS.payDesk], ["link", TODAY_STRINGS.payLink]], "desk"),
    q: el("input", { type: "search", maxLength: 80 }),
    name: el("input", { type: "text", maxLength: 120 }), email: el("input", { type: "email", maxLength: 254 }), phone: el("input", { type: "tel", maxLength: 40 }),
  };
  const results = el("div");
  const book = (customerId) => run(async () => {
    const out = await api("POST", `/admin/rooms/${f.room.value}/book`, {
      customer_id: customerId, day: f.day.value, time: f.time.value, length: Number(f.length.value), pay: f.pay.value,
    });
    if (out.checkout_url) {
      results.replaceChildren(p(TODAY_STRINGS.linkReady), typeof copyField === "function" ? copyField(out.checkout_url) : p(out.checkout_url));
      say("");
      return;
    }
    formBox.replaceChildren();
    say(TODAY_STRINGS.bookedOk);
    await reloadRoomsToday();
  });
  const find = () => run(async () => {
    const out = await api("GET", "/admin/customers", null, { q: f.q.value.trim() });
    const rows = out.customers.map((c) => el("div", { className: "cb-row" }, button(`${c.name || "-"} \u00b7 ${c.email}`, () => book(c.id), { className: "cb-link" })));
    results.replaceChildren(...(rows.length ? rows : [p(TODAY_STRINGS.noMatch, "cb-muted")]));
  });
  const addNew = () => run(async () => {
    const made = await api("POST", "/admin/customers", { name: f.name.value, email: f.email.value, phone: f.phone.value });
    await book(made.id);
  });
  return el("div", { className: "cb-box" }, el("h2", { textContent: TODAY_STRINGS.phone }),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(TODAY_STRINGS.room, f.room), labelled(TODAY_STRINGS.day, f.day), labelled(TODAY_STRINGS.time, f.time),
      labelled(TODAY_STRINGS.length, f.length), labelled(TODAY_STRINGS.pay, f.pay)),
    el("form", { className: "cb-form", onsubmit: (e) => { e.preventDefault(); find(); } }, labelled(TODAY_STRINGS.search, f.q), button(TODAY_STRINGS.find, find, { className: "cb-primary" })),
    results,
    el("h3", { textContent: TODAY_STRINGS.newCustomer }),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(TODAY_STRINGS.name, f.name), labelled(TODAY_STRINGS.email, f.email), labelled(TODAY_STRINGS.phone2, f.phone),
      button(TODAY_STRINGS.addAndBook, addNew, { className: "cb-primary" })),
    button(TODAY_STRINGS.close, () => formBox.replaceChildren()));
}

function blockForm(g, formBox) {
  const f = {
    room: select(roomOptions(g), g.rooms.length ? g.rooms[0].id : ""),
    day: el("input", { type: "date", value: g.day }), from: el("input", { type: "time", value: g.from }), to: el("input", { type: "time", value: g.to }),
    note: el("input", { type: "text", maxLength: 200 }),
  };
  return el("div", { className: "cb-box" }, el("h2", { textContent: TODAY_STRINGS.block }), el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(TODAY_STRINGS.room, f.room), labelled(TODAY_STRINGS.day, f.day), labelled(TODAY_STRINGS.from, f.from), labelled(TODAY_STRINGS.to, f.to), labelled(TODAY_STRINGS.note, f.note),
    button(TODAY_STRINGS.blockAdd, () => run(async () => {
      await api("POST", `/admin/rooms/${f.room.value}/blocks`, {
        starts_at: zonedInstant(f.day.value, f.from.value, g.timezone), ends_at: zonedInstant(f.day.value, f.to.value, g.timezone), note: f.note.value.trim(),
      });
      formBox.replaceChildren();
      say(TODAY_STRINGS.blocked);
      await reloadRoomsToday();
    }), { className: "cb-primary" }),
    button(TODAY_STRINGS.close, () => formBox.replaceChildren())));
}

function blockDetails(b, tz) {
  return el("div", { className: "cb-box" }, el("h2", { textContent: TODAY_STRINGS.block }),
    p(`${localHM(b.starts_at, tz)}-${localHM(b.ends_at, tz)} ${b.note || ""}`),
    confirmButton(TODAY_STRINGS.blockDelete, TODAY_STRINGS.blockDeleteArmed, TODAY_STRINGS.blockDeleteHint, () => run(async () => {
      await api("POST", `/admin/room-blocks/${b.id}/delete`, {});
      say(TODAY_STRINGS.blockDeleted);
      await reloadRoomsToday();
    })));
}

function bookingDetails(b, tz) {
  const g = rt.grid;
  const isOwner = state.status && state.status.role === "owner";
  const box = el("div", { className: "cb-box" });
  const paidText = b.paid ? TODAY_STRINGS.paid : TODAY_STRINGS.notPaid;
  const facts = el("dl", { className: "cb-facts" });
  for (const [k, v] of [
    [TODAY_STRINGS.who, b.customer_name || "-"], [TODAY_STRINGS.when, `${localHM(b.starts_at, tz)}-${localHM(b.ends_at, tz)}`],
    [TODAY_STRINGS.paidWith, `${b.paid_with} (${paidText})`], [TODAY_STRINGS.status, TODAY_STRINGS[b.status] || b.status],
  ]) facts.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
  const actions = el("div", { className: "cb-row" });
  const refund = el("input", { type: "checkbox", disabled: !isOwner });
  actions.append(
    button(TODAY_STRINGS.move, () => box.append(moveForm(b, g))),
    confirmButton(TODAY_STRINGS.cancelBooking, TODAY_STRINGS.cancelArmed, TODAY_STRINGS.cancelHint, () => run(async () => {
      const out = await api("POST", `/admin/room-bookings/${b.id}/cancel`, { refund: refund.checked });
      say(out.refund ? `${TODAY_STRINGS.cancelled} ${TODAY_STRINGS.refunded}` : TODAY_STRINGS.cancelled);
      await reloadRoomsToday();
    })),
    labelled(TODAY_STRINGS.refundLate, refund));
  if (b.source === "desk" && !b.paid) {
    const method = select([["cash", TODAY_STRINGS.cash], ["card", TODAY_STRINGS.card]], "cash");
    actions.append(method, button(TODAY_STRINGS.markPaid, () => run(async () => {
      await api("POST", `/admin/room-bookings/${b.id}/paid`, { method: method.value });
      say(TODAY_STRINGS.paidOk);
      await reloadRoomsToday();
    }), { className: "cb-primary" }));
  }
  box.append(el("h2", { textContent: b.customer_name || "-" }), facts, actions);
  return box;
}

function moveForm(b, g) {
  const isOwner = state.status && state.status.role === "owner";
  const f = {
    room: select(roomOptions(g), g.rooms.find((r) => r.bookings.some((x) => x.id === b.id))?.id),
    day: el("input", { type: "date", value: g.day }), time: el("input", { type: "time", value: localHM(b.starts_at, g.timezone) }),
    length: el("input", { type: "number", min: 15, max: 1440, value: String(Math.round((new Date(b.ends_at) - new Date(b.starts_at)) / 60000)) }),
    reprice: el("input", { type: "checkbox", disabled: !isOwner }),
  };
  return el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() }, el("h3", { textContent: TODAY_STRINGS.moveTo }),
    labelled(TODAY_STRINGS.room, f.room), labelled(TODAY_STRINGS.day, f.day), labelled(TODAY_STRINGS.time, f.time), labelled(TODAY_STRINGS.length, f.length),
    labelled(TODAY_STRINGS.reprice, f.reprice),
    button(TODAY_STRINGS.move, () => run(async () => {
      await api("POST", `/admin/room-bookings/${b.id}/move`, {
        room_id: Number(f.room.value), day: f.day.value, time: f.time.value, length: Number(f.length.value), reprice: f.reprice.checked,
      });
      say(TODAY_STRINGS.moved);
      await reloadRoomsToday();
    }), { className: "cb-primary" }));
}

$("#tab-roomstoday").addEventListener("click", () => showTab("roomstoday"));
