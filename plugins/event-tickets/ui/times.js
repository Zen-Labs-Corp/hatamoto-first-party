"use strict";
// Times tab of the admin page: the week board of every entry that is bookable
// by time, the detail of one time (close, size, cancel), the schedule editor
// and the entry picker. The page script hands in its helpers with times.init;
// this file builds nodes with textContent and value only and reaches the
// plugin through the page's api() (the hatamoto bridge), never the network.

const times = (() => {
  let h = null; // { el, api, say, confirmButton, formatMoney, editEntry, openGuests, isOwner } from app.js
  const state = { from: "", entry: "", entries: [], windowDays: 0, detail: 0, act: null, sched: null, dayBoxes: [] };
  const q = (sel) => document.querySelector(sel);

  const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
  const DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
  const PROVIDERS = { stripe: "Stripe", paypal: "PayPal" };
  const DEFAULT_REASON = "Too few guests for this time. Sorry about that.";
  const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

  // ---- Pure helpers

  const pad = (n) => String(n).padStart(2, "0");
  const isoOf = (d) => `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
  const dateOf = (iso) => new Date(Date.UTC(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1, Number(iso.slice(8, 10))));

  // weekStart is the Monday of the week of an ISO date.
  function weekStart(iso) {
    const d = dateOf(iso);
    d.setUTCDate(d.getUTCDate() - ((d.getUTCDay() + 6) % 7));
    return isoOf(d);
  }

  // shiftWeek moves an ISO date by n weeks.
  function shiftWeek(iso, n) {
    const d = dateOf(iso);
    d.setUTCDate(d.getUTCDate() + 7 * n);
    return isoOf(d);
  }

  // weekLabel is "Week of 7 April".
  function weekLabel(iso) {
    const d = dateOf(iso);
    return `Week of ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}`;
  }

  // cellText is a time on the board: "18:00 9/14".
  function cellText(t) { return `${t.time} ${t.booked}/${t.capacity}`; }

  // flagText is what the board says under a time, or "".
  function flagText(t) {
    switch (t.flag) {
      case "below_min": return "below min";
      case "full": return "full";
      case "closed": return "closed";
      case "cancelled": return t.left > 0 ? `cancelled · ${t.left} left` : "cancelled";
      default: return "";
    }
  }

  const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

  // whole reads a count: an integer, or null for an empty field; NaN is a mistake.
  function whole(text) {
    const s = String(text).trim();
    return s === "" ? null : /^\d{1,6}$/.test(s) ? Number(s) : NaN;
  }

  // cancelText is the sentence under "Cancel <time>?". Money and providers are
  // only in the reply for an owner.
  function cancelText(d, money) {
    let s = `${plural(d.bookings, "booking", "bookings")}, ${plural(d.guests, "guest", "guests")}. Each gets a mail with your reason and a link to pick another time`;
    if (d.refund_cents > 0) {
      const names = (d.providers || []).map((p) => PROVIDERS[p] || p).sort().join(" and ");
      s += `, and a full refund of ${money(d.refund_cents, d.currency)} in total through ${names}`;
    }
    return `${s}. This cannot be undone.`;
  }

  // ---- Board

  async function run(fn) {
    try { return await fn(); } catch (e) { h.say(e.message, true); return undefined; }
  }

  function fillEntrySelect() {
    const sel = q("#tm-entry");
    const keep = state.entry;
    sel.replaceChildren(h.el("option", { value: "", textContent: "All entries" }), ...state.entries.map((e) => h.el("option", { value: e.id, textContent: e.name })));
    sel.value = keep;
    q("#tm-edit-sched").hidden = !keep;
  }

  function timeButton(t) {
    const flag = flagText(t);
    const b = h.el("button", { type: "button", textContent: cellText(t) });
    b.addEventListener("click", () => showTime(t.id));
    return h.el("div", {}, b, ...(flag ? [h.el("div", { className: `muted tm-flag tm-${t.flag}`, textContent: flag })] : []));
  }

  function renderBoard(data) {
    q("#tm-week").textContent = weekLabel(data.from);
    q("#tm-head").replaceChildren(h.el("tr", {}, h.el("th", { textContent: "" }), ...data.days.map((d) => h.el("th", { textContent: d.label }))));
    const rows = data.entries.map((e) => h.el("tr", {},
      h.el("td", {}, h.el("strong", { textContent: e.name }), h.el("div", { className: "muted", textContent: e.weekly || "" })),
      ...data.days.map((d) => h.el("td", { className: "tm-day" }, ...data.times.filter((t) => t.entry === e.id && t.date === d.date).map(timeButton)))));
    q("#tm-rows").replaceChildren(...rows);
    q("#tm-board").hidden = !rows.length;
    q("#tm-state").textContent = rows.length ? "" : "No entry has times yet. Use Make an entry bookable.";
    q("#tm-foot").textContent = rows.length
      ? `Times are made ${data.window_days} days ahead and refreshed every hour. Changing the schedule never moves a time that already has bookings; it is listed for you to handle.` : "";
  }

  async function loadBoard() {
    const data = await run(() => h.api("GET", "/admin/times", null, { from: state.from, entry: state.entry }));
    if (!data) return;
    state.from = data.from;
    state.windowDays = data.window_days;
    if (!state.entry || !state.entries.length) state.entries = data.entries;
    fillEntrySelect();
    renderBoard(data);
  }

  function open() {
    if (!state.from) state.from = weekStart(isoOf(new Date()));
    return loadBoard();
  }

  function shift(n) { state.from = shiftWeek(state.from, n); return loadBoard(); }

  // ---- Time detail

  async function showTime(id) {
    const d = await run(() => h.api("GET", `/admin/times/${encodeURIComponent(id)}`));
    if (!d) return;
    state.detail = d.id;
    q("#tm-detail").hidden = false;
    q("#tm-d-title").textContent = `${d.label} · ${d.entry.name}`;
    let facts = `${d.booked} of ${d.capacity} booked`;
    if (d.min_guests) facts += ` · minimum ${d.min_guests}`;
    if (d.min_guests && d.decide_at_label) facts += ` · decision time ${d.decide_at_label}`;
    q("#tm-d-facts").textContent = facts;
    const cancelled = d.status === "cancelled";
    q("#tm-d-cancelled").hidden = !cancelled;
    if (cancelled) q("#tm-d-cancelled").textContent = `Cancelled · ${d.cancel_reason}${d.left > 0 ? ` · ${d.left} left to refund` : ""}`;
    q("#tm-d-actions").hidden = cancelled;
    q("#tm-d-guests").textContent = `Guest list (${d.bookings})`;
    state.act = { guests: () => h.openGuests(d.entry.id, d.id), close: () => setStatus(d.id, d.status === "closed" ? "open" : "closed"), size: () => setSize(d.id) };
    q("#tm-d-close").textContent = d.status === "closed" ? "Open sales" : "Close sales";
    q("#tm-d-cap").value = String(d.capacity);
    // Money is the owner's: the reply carries refund_cents only for an owner.
    const mayCancel = h.isOwner() && !cancelled && typeof d.refund_cents === "number";
    q("#tm-d-cancel").hidden = !mayCancel;
    if (mayCancel) {
      const text = cancelText(d, h.formatMoney);
      q("#tm-d-cancel-title").textContent = `Cancel ${d.label}?`;
      q("#tm-d-cancel-text").textContent = text;
      q("#tm-d-reason").value = DEFAULT_REASON;
      q("#tm-d-cancel-act").replaceChildren(h.confirmButton("Cancel this time", "Cancel and refund", text, () => doCancel(d.id)));
    }
  }

  const refresh = async (id) => { await loadBoard(); await showTime(id); };

  function setStatus(id, status) {
    return run(async () => {
      await h.api("POST", `/admin/times/${encodeURIComponent(id)}`, { status });
      h.say(status === "closed" ? "Sales are closed for this time." : "Sales are open again.");
      await refresh(id);
    });
  }

  function setSize(id) {
    return run(async () => {
      const capacity = whole(q("#tm-d-cap").value);
      if (!(capacity >= 1 && capacity <= 100000)) throw new Error("Give the places as a number, 1 to 100000.");
      await h.api("POST", `/admin/times/${encodeURIComponent(id)}`, { capacity });
      h.say("Saved.");
      await refresh(id);
    });
  }

  function doCancel(id) {
    return run(async () => {
      const data = await h.api("POST", `/admin/times/${encodeURIComponent(id)}/cancel`, { reason: q("#tm-d-reason").value.trim() });
      h.say(data.already ? "This time was already cancelled." : "Cancelled. Guests are mailed and refunds run in the next minutes; progress shows here.");
      await refresh(id);
    });
  }

  function init(helpers) {
    h = helpers;
    q("#tm-prev").addEventListener("click", () => shift(-1));
    q("#tm-next").addEventListener("click", () => shift(1));
    q("#tm-today").addEventListener("click", () => { state.from = weekStart(isoOf(new Date())); return loadBoard(); });
    q("#tm-entry").addEventListener("change", () => { state.entry = q("#tm-entry").value; return loadBoard(); });
    q("#tm-d-guests").addEventListener("click", () => state.act && state.act.guests());
    q("#tm-d-close").addEventListener("click", () => state.act && state.act.close());
    q("#tm-d-size").addEventListener("click", () => state.act && state.act.size());
  }

  return { init, open, entries: () => state.entries, showTime, weekStart, shiftWeek, weekLabel, cellText, flagText, cancelText };
})();

if (typeof module !== "undefined") module.exports = times;
