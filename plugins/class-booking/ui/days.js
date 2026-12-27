// Class booking admin page: the "Desk days" panel of the Timetable tab and the
// arrival info of a room. Desk days are rules of kind "day": one rule per
// weekday, shown here as one row per set of days. It is loaded after app.js and
// uses its helpers. Text is set with textContent or value, never as markup.

const DAY_STRINGS = {
  title: "Desk days",
  hint: "Open desk hours people can book by the day. One row covers the days ticked.",
  none: "No desk days yet.",
  add: "+ Desk days", edit: "Edit", name: "Title", days: "Days", hours: "Hours", to: "to", desks: "Desks", room: "Room",
  deskHint: "room's", cancelFor: "Cancel free until", hoursBefore: "hours before start", cancelHint: "0 to 168 hours.",
  save: "Save", close: "Close", saved: "Desk days saved.", noRooms: "Add a room on the Rooms tab first.",
  needDay: "Tick at least one day.", needTitle: "Enter a title.", badHours: "Check the hours: the end must be after the start, up to 24 hours.",
  stop: "Stop", stopArmed: "Confirm stop", stopHint: "Click Confirm stop: future days with no bookings are removed.", stopped: "Desk days stopped.",
  sameDay: "the same day", dayBefore: "the day before",
  arrival: "Arrival info (shown to buyers only)", arrivalHint: "Up to 1000 characters. Only people who booked a desk day see it.", arrivalSaved: "Arrival info saved.",
};

const DAY_DEFAULT_CANCEL = 14;
const DAY_MAX_ARRIVAL = 1000;

function hhmm(min) {
  const m = ((min % 1440) + 1440) % 1440;
  return `${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}`;
}

function clockMinutes(text) {
  const m = /^(\d\d):(\d\d)$/.exec(text || "");
  return m ? Number(m[1]) * 60 + Number(m[2]) : null;
}

// cancelUntilText is the live line under the cancel window: the clock time
// before which a cancel is free, for a day starting at start.
function cancelUntilText(start, hours) {
  const s = clockMinutes(start);
  if (s === null || !Number.isFinite(hours) || hours < 0) return "";
  const t = s - hours * 60;
  const back = Math.ceil(-t / 1440);
  const when = back <= 0 ? DAY_STRINGS.sameDay : back === 1 ? DAY_STRINGS.dayBefore : `${back} days before`;
  return `${DAY_STRINGS.cancelFor} ${hours} ${DAY_STRINGS.hoursBefore} (= ${hhmm(t)}, ${when})`;
}

// dayGroups folds the active day rules into one entry per set of days.
function dayGroups(rules) {
  const groups = new Map();
  for (const r of rules) {
    if (r.kind !== "day") continue;
    const key = [r.title, r.room_id, r.start_local, r.duration_minutes, r.capacity, r.cancel_hours, r.valid_from, r.valid_until].join("|");
    if (!groups.has(key)) groups.set(key, { first: r, byDay: new Map() });
    groups.get(key).byDay.set(r.weekday, r.id);
  }
  return [...groups.values()];
}

function renderDeskDays(container, tt) {
  const formBox = el("div");
  const groups = dayGroups(tt.rules || []);
  const rows = groups.map((g) => {
    const r = g.first;
    const days = DAYS.filter((_, i) => g.byDay.has(i + 1)).join(", ");
    const end = hhmm(clockMinutes(r.start_local) + r.duration_minutes);
    return el("tr", {},
      el("td", { textContent: r.title }), el("td", { textContent: days }),
      el("td", { textContent: `${r.start_local} - ${end}` }),
      el("td", { textContent: roomName(r.room_id) }),
      el("td", { className: "cb-actions" },
        button(DAY_STRINGS.edit, () => formBox.replaceChildren(deskDaysForm(tt, g, formBox, container))),
        confirmButton(DAY_STRINGS.stop, DAY_STRINGS.stopArmed, DAY_STRINGS.stopHint, () => run(async () => {
          for (const id of g.byDay.values()) await api("POST", `/admin/rules/${id}/delete`, {});
          await refreshDeskDays(container);
          say(DAY_STRINGS.stopped);
        }))));
  });
  const table = rows.length
    ? el("div", { className: "cb-scroll" }, el("table", {}, el("thead", {}, el("tr", {},
      ...[DAY_STRINGS.name, DAY_STRINGS.days, DAY_STRINGS.hours, DAY_STRINGS.room].map((t) => el("th", { textContent: t })), el("th"))),
      el("tbody", {}, ...rows)))
    : p(DAY_STRINGS.none, "cb-muted");
  container.replaceChildren(el("h2", { textContent: DAY_STRINGS.title }), p(DAY_STRINGS.hint, "cb-hint"), table,
    el("div", { className: "cb-row" }, button(DAY_STRINGS.add, () => formBox.replaceChildren(deskDaysForm(tt, null, formBox, container)), { className: "cb-primary" })), formBox);
}

async function refreshDeskDays(container) {
  await loadTimetable();
  renderDeskDays(container, state.tt);
}

// deskDaysForm adds desk days, or edits the group g: ticking a day adds its
// rule, unticking one stops it.
function deskDaysForm(tt, g, formBox, container) {
  if (!roomOptions(tt).length) return p(DAY_STRINGS.noRooms, "cb-hint");
  const r = g ? g.first : null;
  const f = {
    title: el("input", { type: "text", maxLength: 80, value: r ? r.title : "" }),
    start: el("input", { type: "time", value: r ? r.start_local : "09:00" }),
    end: el("input", { type: "time", value: r ? hhmm(clockMinutes(r.start_local) + r.duration_minutes) : "17:00" }),
    desks: el("input", { type: "number", min: 1, max: 500, value: r && r.capacity ? r.capacity : "", placeholder: DAY_STRINGS.deskHint }),
    room: select(roomOptions(tt), r ? r.room_id : roomOptions(tt)[0][0]),
    cancel: el("input", { type: "number", min: 0, max: 168, value: r && r.cancel_hours != null ? r.cancel_hours : DAY_DEFAULT_CANCEL, title: DAY_STRINGS.cancelHint }),
  };
  const ticks = DAYS.map((d, i) => ({ day: i + 1, box: el("input", { type: "checkbox", checked: g ? g.byDay.has(i + 1) : i < 5 }), label: d }));
  const live = p("", "cb-muted");
  const sync = () => { live.textContent = cancelUntilText(f.start.value, Number(f.cancel.value)); };
  f.start.addEventListener("input", sync);
  f.cancel.addEventListener("input", sync);
  sync();
  const submit = button(DAY_STRINGS.save, () => run(async () => {
    const title = f.title.value.trim();
    const s = clockMinutes(f.start.value);
    let minutes = clockMinutes(f.end.value) - s;
    if (minutes <= 0) minutes += 1440; // an end at or before the start runs into the next day
    if (!title) { say(DAY_STRINGS.needTitle, true); return; }
    if (s === null || !Number.isFinite(minutes) || minutes < 5 || minutes > 1440) { say(DAY_STRINGS.badHours, true); return; }
    if (!ticks.some((t) => t.box.checked)) { say(DAY_STRINGS.needDay, true); return; }
    for (const t of ticks) {
      const id = g ? g.byDay.get(t.day) : undefined;
      if (t.box.checked) {
        await api("POST", "/admin/rules", {
          id: id || 0, kind: "day", title, room_id: Number(f.room.value), weekday: t.day, start_local: f.start.value,
          duration_minutes: minutes, capacity: intOrNull(f.desks.value), cancel_hours: intOrNull(f.cancel.value),
          valid_from: r ? r.valid_from : "", valid_until: r && r.valid_until ? r.valid_until : "",
        });
      } else if (id) {
        await api("POST", `/admin/rules/${id}/delete`, {});
      }
    }
    await refreshDeskDays(container);
    say(DAY_STRINGS.saved);
  }), { className: "cb-primary" });
  return el("div", { className: "cb-box" }, el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(DAY_STRINGS.name, f.title),
    el("fieldset", {}, el("legend", { textContent: DAY_STRINGS.days }), ...ticks.map((t) => el("label", {}, t.box, t.label))),
    labelled(`${DAY_STRINGS.hours}: ${STRINGS.from}`, f.start), labelled(DAY_STRINGS.to, f.end),
    labelled(DAY_STRINGS.desks, f.desks), labelled(DAY_STRINGS.room, f.room),
    labelled(`${DAY_STRINGS.cancelFor} (${DAY_STRINGS.hoursBefore})`, f.cancel), live,
    submit, button(DAY_STRINGS.close, () => formBox.replaceChildren())));
}

// renderArrival returns the table row under a room with its arrival info: the
// text only buyers of a desk day see. It posts the room's own values with it.
function renderArrival(roomRow, room) {
  const text = el("textarea", { rows: 3, maxLength: DAY_MAX_ARRIVAL, value: room.arrival_text || "", title: DAY_STRINGS.arrivalHint });
  const save = button(DAY_STRINGS.save, () => run(async () => {
    await api("POST", "/admin/rooms", { id: room.id, name: room.name, capacity: room.capacity, active: room.active, arrival_text: text.value });
    say(DAY_STRINGS.arrivalSaved);
  }), { className: "cb-primary" });
  const row = el("tr", {}, el("td", { colSpan: 4 }, el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(DAY_STRINGS.arrival, text), p(DAY_STRINGS.arrivalHint, "cb-muted"), save)));
  roomRow.after(row);
  return row;
}
