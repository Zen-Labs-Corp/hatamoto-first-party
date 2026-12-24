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

  // flagText is what the board says under a time, or "": "cancelled · storm · 1 left".
  function flagText(t) {
    switch (t.flag) {
      case "below_min": return "below min";
      case "full": return "full";
      case "closed": return "closed";
      case "cancelled": return ["cancelled", t.reason, t.left > 0 ? `${t.left} left` : ""].filter(Boolean).join(" · ");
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

  // parseTimes reads "18:00, Sat 10:00" into schedule times, or { error }.
  function parseTimes(text) {
    const out = [];
    for (const part of String(text).split(",").map((s) => s.trim()).filter(Boolean)) {
      const m = /^(?:([A-Za-z]{3}(?:\/[A-Za-z]{3})*)\s+)?([01]\d|2[0-3]):([0-5]\d)$/.exec(part);
      if (!m) return { error: `"${part}" is not a time. Write it as 18:00, or Sat 10:00 for one weekday.` };
      const t = { at: `${m[2]}:${m[3]}` };
      if (m[1]) {
        const days = [];
        for (const name of m[1].split("/")) {
          const i = DAYS.findIndex((d) => d.toLowerCase() === name.toLowerCase());
          if (i < 0) return { error: `"${name}" is not a weekday. Use Mon, Tue, Wed, Thu, Fri, Sat or Sun.` };
          days.push(i + 1);
        }
        t.weekdays = days;
      }
      out.push(t);
    }
    return out.length ? out : { error: "Give at least one time of day, for example 18:00." };
  }

  // timesText is parseTimes backwards.
  function timesText(list) {
    return (list || []).map((t) => (t.weekdays && t.weekdays.length ? `${t.weekdays.map((d) => DAYS[d - 1]).join("/")} ${t.at}` : t.at)).join(", ");
  }

  // parseDates reads "2027-04-18, 2027-05-01" into a list, or { error }.
  function parseDates(text) {
    const out = [];
    for (const part of String(text).split(",").map((s) => s.trim()).filter(Boolean)) {
      if (!DATE_RE.test(part) || Number.isNaN(dateOf(part).getTime())) return { error: `"${part}" is not a date. Write it as 2027-04-18.` };
      out.push(part);
    }
    return out;
  }

  // zoneFor is the zone a schedule form starts with: its own, else the browser's.
  function zoneFor(s, browser) { return (s && s.time_zone) || browser || ""; }

  function browserZone() {
    try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { return ""; }
  }

  // scheduleRequest is the body of POST /admin/schedules from the form values
  // (f), or { error } for a value the server would refuse.
  function scheduleRequest(f) {
    if (!f.entry) return { error: "Pick an entry." };
    if (!DATE_RE.test(String(f.starts_on).trim())) return { error: "Give the first day as a date, for example 2027-04-01." };
    const ends = String(f.ends_on || "").trim();
    if (ends && !DATE_RE.test(ends)) return { error: "Give the last day as a date, or leave it empty." };
    const weekdays = (f.days || []).map((on, i) => (on ? i + 1 : 0)).filter(Boolean);
    if (!weekdays.length) return { error: "Pick at least one weekday." };
    const slots = parseTimes(f.times);
    if (slots.error) return slots;
    const closed = parseDates(f.closed);
    if (closed.error) return closed;
    const minutes = whole(f.minutes);
    if (!(minutes >= 1 && minutes <= 1440)) return { error: "Give the length in minutes, 1 to 1440." };
    const cap = whole(f.capacity);
    if (!(cap >= 1 && cap <= 100000)) return { error: "Give the places per time, 1 to 100000." };
    const minGuests = whole(f.min_guests);
    if (Number.isNaN(minGuests) || (minGuests !== null && (minGuests < 1 || minGuests > cap))) return { error: "The minimum is between 1 and the places per time." };
    let decide = whole(f.decide_hours);
    if (Number.isNaN(decide) || (decide !== null && decide > 720)) return { error: "Decision time is 0 to 720 hours." };
    if (minGuests === null) decide = null;
    const notice = whole(f.notice_hours);
    if (notice === null || Number.isNaN(notice) || notice > 720) return { error: "Booking notice is 0 to 720 hours." };
    const minParty = whole(f.min_party) ?? 1;
    const maxParty = whole(f.max_party);
    if (!(minParty >= 1) || Number.isNaN(maxParty) || (maxParty !== null && (maxParty < minParty || maxParty > 100))) return { error: "The largest group is between the smallest group and 100." };
    const zone = String(f.time_zone || "").trim();
    if (!zone) return { error: "Give the time zone, for example Europe/Lisbon." };
    return {
      id: f.id || 0, entry: f.entry, starts_on: String(f.starts_on).trim(), ends_on: ends, weekdays, times: slots, duration_minutes: minutes, capacity: cap,
      closed_dates: closed, time_zone: zone, notice_hours: notice, min_party: minParty, max_party: maxParty, min_guests: minGuests, decide_hours: decide,
    };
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
    q("#tm-keys").hidden = data.hold_keys !== false;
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
    if (cancelled) q("#tm-d-cancelled").textContent = `Cancelled · ${d.cancel_reason}${d.left > 0 ? ` · ${d.left} left to refund` : ""}${d.stuck > 0 ? ` · ${d.stuck} need your attention, refund from Orders` : ""}`;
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
      const keep = h.el("button", { type: "button", textContent: "Keep it" });
      keep.addEventListener("click", () => { q("#tm-d-cancel").hidden = true; });
      q("#tm-d-cancel-act").replaceChildren(h.confirmButton("Cancel this time", "Cancel and refund", "", () => doCancel(d.id)), keep);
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

  // ---- One-off time

  function openOneOff() {
    if (!state.entry) { h.say("Pick an entry first.", true); return; }
    h.say("");
    q("#tm-oneoff").hidden = false;
  }

  function saveOneOff() {
    return run(async () => {
      const body = { entry: state.entry, date: q("#tm-o-date").value.trim(), time: q("#tm-o-time").value.trim(), duration_minutes: whole(q("#tm-o-minutes").value), capacity: whole(q("#tm-o-cap").value) };
      if (!DATE_RE.test(body.date) || !/^\d{2}:\d{2}$/.test(body.time) || !(body.duration_minutes >= 1) || !(body.capacity >= 1)) throw new Error("Give the day (2027-04-10), the time (18:00), the length in minutes and the places.");
      await h.api("POST", "/admin/times", body);
      h.say("Time added.");
      q("#tm-oneoff").hidden = true;
      await loadBoard();
    });
  }

  // ---- Entry picker

  function renderPicker(list) {
    q("#tm-p-state").textContent = list.length ? "" : "No published entries found.";
    q("#tm-p-rows").replaceChildren(...list.map((e) => {
      const b = h.el("button", { type: "button", textContent: e.scheduled ? "Edit schedule" : "Add times" });
      b.addEventListener("click", () => openSchedule(e));
      return h.el("tr", {}, h.el("td", { textContent: e.name }), h.el("td", { textContent: e.scheduled ? "has times" : "" }), h.el("td", {}, b));
    }));
  }

  function searchEntries() {
    return run(async () => {
      const data = await h.api("GET", "/admin/schedules", null, { type: q("#tm-p-type").value.trim(), q: q("#tm-p-q").value.trim() });
      renderPicker(data.entries || []);
    });
  }

  // ---- Schedule editor

  function fillSchedule(s) {
    const f = state.sched;
    f.id = s.id || 0;
    q("#tm-s-start").value = s.starts_on || "";
    q("#tm-s-end").value = s.ends_on || "";
    state.dayBoxes.forEach((box, i) => { box.checked = (s.weekdays || []).includes(i + 1); });
    q("#tm-s-times").value = timesText(s.times);
    q("#tm-s-minutes").value = String(s.duration_minutes || 120);
    q("#tm-s-cap").value = String(s.capacity || 10);
    q("#tm-s-min").value = s.min_guests == null ? "" : String(s.min_guests);
    q("#tm-s-decide").value = String(s.decide_hours == null ? 24 : s.decide_hours);
    q("#tm-s-notice").value = String(s.notice_hours || 0);
    q("#tm-s-party-min").value = String(s.min_party || 1);
    q("#tm-s-party-max").value = s.max_party == null ? "" : String(s.max_party);
    q("#tm-s-closed").value = (s.closed_dates || []).join(", ");
    q("#tm-s-zone").value = zoneFor(s, browserZone());
  }

  function readSchedule() {
    return {
      id: state.sched.id, entry: state.sched.entry.id, starts_on: q("#tm-s-start").value, ends_on: q("#tm-s-end").value,
      days: state.dayBoxes.map((b) => b.checked), times: q("#tm-s-times").value, minutes: q("#tm-s-minutes").value, capacity: q("#tm-s-cap").value,
      min_guests: q("#tm-s-min").value, decide_hours: q("#tm-s-decide").value, notice_hours: q("#tm-s-notice").value,
      min_party: q("#tm-s-party-min").value, max_party: q("#tm-s-party-max").value, closed: q("#tm-s-closed").value, time_zone: q("#tm-s-zone").value,
    };
  }

  function renderNeeds(needs) {
    q("#tm-s-needs-title").hidden = !needs.length;
    q("#tm-s-needs").replaceChildren(...needs.map((n) => h.el("li", { textContent: `${n.label} · ${n.booked} booked · no longer in the schedule` })));
  }

  // pickSchedule opens schedule n of the entry in the form (a new one when n is -1).
  function pickSchedule(n) {
    const list = state.sched.list;
    fillSchedule(n >= 0 && list[n] ? list[n] : { starts_on: isoOf(new Date()), weekdays: [1, 2, 3, 4, 5, 6, 7], times: [], duration_minutes: 120, capacity: 10 });
    q("#tm-s-which").value = String(n);
  }

  function renderWhich() {
    const list = state.sched.list;
    q("#tm-s-which").replaceChildren(...list.map((s, i) => h.el("option", { value: String(i), textContent: `${s.starts_on} to ${s.ends_on || "open"}` })),
      h.el("option", { value: "-1", textContent: "New schedule" }));
  }

  function openSchedule(entry) {
    return run(async () => {
      const data = await h.api("GET", "/admin/schedules", null, { entry: entry.id });
      state.sched = { entry: { id: data.entry.id, name: data.entry.name }, list: data.schedules || [], id: 0 };
      q("#tm-sched").hidden = false;
      q("#tm-pick").hidden = true;
      q("#tm-s-title").textContent = `Schedule · ${data.entry.name}`;
      q("#tm-s-note").textContent = `Times are made ${data.window_days} days ahead and refreshed every hour. Changing the schedule never moves a time that already has bookings; it is listed for you to handle.`;
      renderWhich();
      pickSchedule(state.sched.list.length ? 0 : -1);
      renderNeeds(data.needs_you || []);
      h.say("");
    });
  }

  function editSchedule() {
    const e = state.entries.find((x) => x.id === state.entry);
    return e ? openSchedule(e) : undefined;
  }

  function saveSchedule() {
    return run(async () => {
      const body = scheduleRequest(readSchedule());
      if (body.error) throw new Error(body.error);
      const data = await h.api("POST", "/admin/schedules", body);
      state.sched.list = data.schedules || [];
      renderWhich();
      pickSchedule(state.sched.list.findIndex((s) => s.id === data.id));
      renderNeeds(data.needs_you || []);
      h.say("Saved. Times without bookings were remade; times with bookings are kept.");
      await loadBoard();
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
    q("#tm-add").addEventListener("click", openOneOff);
    q("#tm-o-save").addEventListener("click", saveOneOff);
    q("#tm-o-close").addEventListener("click", () => { q("#tm-oneoff").hidden = true; });
    q("#tm-new").addEventListener("click", () => { q("#tm-pick").hidden = false; });
    q("#tm-p-go").addEventListener("click", searchEntries);
    q("#tm-p-close").addEventListener("click", () => { q("#tm-pick").hidden = true; });
    q("#tm-edit-sched").addEventListener("click", editSchedule);
    state.dayBoxes = DAYS.map((name) => h.el("input", { type: "checkbox" }));
    q("#tm-s-days").replaceChildren(...DAYS.map((name, i) => h.el("label", {}, state.dayBoxes[i], ` ${name} `)));
    q("#tm-s-which").addEventListener("change", () => pickSchedule(Number(q("#tm-s-which").value)));
    q("#tm-s-save").addEventListener("click", saveSchedule);
    q("#tm-s-prices").addEventListener("click", () => h.editEntry(state.sched.entry.id));
    q("#tm-s-close").addEventListener("click", () => { q("#tm-sched").hidden = true; });
  }

  return { init, open, entries: () => state.entries, showTime, weekStart, shiftWeek, weekLabel, cellText, flagText, cancelText, parseTimes, timesText, parseDates, zoneFor, scheduleRequest };
})();

if (typeof module !== "undefined") module.exports = times;
