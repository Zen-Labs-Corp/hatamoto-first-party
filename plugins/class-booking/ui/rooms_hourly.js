// Class booking admin page: the "Hourly booking" row under each room on the
// Rooms tab. It is loaded after app.js and uses its helpers. Text is set with
// textContent or value, never as markup. The server sends the rules in the
// room's own clock, so this page does no time zone arithmetic.

const HOURLY_STRINGS = {
  title: "Hourly booking", enabled: "Open for hourly booking", hours: "Open hours", closed: "Closed", addWindow: "+ Opening", removeWindow: "Remove",
  opens: "Opens", closes: "Closes", step: "Start every", stepDefault: "the default", minutes: "minutes",
  min: "Shortest (minutes)", max: "Longest (minutes)", buffer: "Gap after a booking (minutes)", lead: "Book at least (minutes) ahead", horizon: "Book at most (days) ahead",
  hourPrice: "Price per hour", halfDayPrice: "Half-day price", dayPrice: "Day price", capHint: "Leave empty for no half-day or day price. The cheaper price applies.",
  ownerPrices: "Only the owner can change prices.", cancelWindow: "Free cancel until (hours before)", cancelHint: "Empty uses the setting.",
  entry: "Space entry id", entryHint: "The id of the space entry this room shows on the site. One room per entry.",
  save: "Save", saved: "Hourly booking saved.", priceBad: "Enter each price as a number, for example 12.50.", windowBad: "Each opening needs an opening time before its closing time.",
};

// Monday first, as the rest of the page; day is the server's weekday (0 = Sunday).
const HOURLY_DAYS = [[1, "Mon"], [2, "Tue"], [3, "Wed"], [4, "Thu"], [5, "Fri"], [6, "Sat"], [0, "Sun"]];
const HOURLY_STEPS = [15, 30, 60];

function hourlyNumber(value, label) {
  return labelled(label, el("input", { type: "number", min: 0, value: String(value) }));
}

// hourlyWindows is the editor of the openings: one block per weekday, each
// with any number of opens/closes pairs. read() answers the list for the server.
function hourlyWindows(windows) {
  const box = el("div");
  const days = HOURLY_DAYS.map(([day, name]) => {
    const list = el("div");
    const add = (opens, closes) => {
      const row = el("span", { className: "cb-row" },
        el("input", { type: "time", value: opens, title: HOURLY_STRINGS.opens }), "-", el("input", { type: "time", value: closes, title: HOURLY_STRINGS.closes }));
      row.append(button(HOURLY_STRINGS.removeWindow, () => row.remove()));
      list.append(row);
    };
    for (const w of windows.filter((x) => x.day === day)) add(w.opens, w.closes);
    box.append(el("div", { className: "cb-row" }, el("strong", { textContent: name }), list, button(HOURLY_STRINGS.addWindow, () => add("09:00", "17:00"))));
    return { day, list };
  });
  const read = () => days.flatMap(({ day, list }) => [...list.children].map((row) => {
    const [a, b] = row.querySelectorAll("input");
    return { day, opens: a.value, closes: b.value };
  }));
  return { box, read };
}

// renderHourly returns the table row under a room with its hourly rules.
function renderHourly(roomRow, room) {
  const h = room.hours || {};
  const isOwner = state.status && state.status.role === "owner";
  const meta = state.roomsMeta || { currency: "EUR", stepDefault: 30 };
  const f = {
    enabled: el("input", { type: "checkbox", checked: Boolean(h.enabled) }),
    step: select([["", `${HOURLY_STRINGS.stepDefault} (${meta.stepDefault} ${HOURLY_STRINGS.minutes})`], ...HOURLY_STEPS.map((n) => [n, `${n} ${HOURLY_STRINGS.minutes}`])], h.step_minutes),
    min: el("input", { type: "number", min: 15, max: 1440, value: String(h.min_minutes ?? 30) }),
    max: el("input", { type: "number", min: 15, max: 1440, value: String(h.max_minutes ?? 480) }),
    buffer: el("input", { type: "number", min: 0, max: 240, value: String(h.buffer_minutes ?? 0) }),
    lead: el("input", { type: "number", min: 0, max: 10080, value: String(h.lead_minutes ?? 60) }),
    horizon: el("input", { type: "number", min: 1, max: 365, value: String(h.horizon_days ?? 60) }),
    hour: el("input", { type: "text", inputMode: "decimal", size: 8, value: fromMinor(h.hour_price ?? 0, meta.currency), disabled: !isOwner }),
    half: el("input", { type: "text", inputMode: "decimal", size: 8, value: h.half_day_price == null ? "" : fromMinor(h.half_day_price, meta.currency), disabled: !isOwner }),
    day: el("input", { type: "text", inputMode: "decimal", size: 8, value: h.day_price == null ? "" : fromMinor(h.day_price, meta.currency), disabled: !isOwner }),
    cancel: el("input", { type: "number", min: 0, max: 168, value: h.cancel_window_hours == null ? "" : String(h.cancel_window_hours) }),
    entry: el("input", { type: "text", maxLength: 64, value: h.entry_id || "" }),
  };
  const windows = hourlyWindows(h.open_hours || []);
  const save = button(HOURLY_STRINGS.save, () => run(async () => {
    const open = windows.read();
    if (open.some((w) => !w.opens || !w.closes || w.opens >= w.closes)) { say(HOURLY_STRINGS.windowBad, true); return; }
    const body = {
      enabled: f.enabled.checked, open_hours: open, step_minutes: f.step.value === "" ? null : Number(f.step.value),
      min_minutes: Number(f.min.value), max_minutes: Number(f.max.value), buffer_minutes: Number(f.buffer.value),
      lead_minutes: Number(f.lead.value), horizon_days: Number(f.horizon.value),
      cancel_window_hours: intOrNull(f.cancel.value), entry_id: f.entry.value.trim() || null,
    };
    if (isOwner) {
      const hour = toMinor(f.hour.value, meta.currency);
      const half = f.half.value.trim() === "" ? null : toMinor(f.half.value, meta.currency);
      const day = f.day.value.trim() === "" ? null : toMinor(f.day.value, meta.currency);
      if (hour === null || (f.half.value.trim() !== "" && half === null) || (f.day.value.trim() !== "" && day === null)) { say(HOURLY_STRINGS.priceBad, true); return; }
      Object.assign(body, { hour_price: hour, half_day_price: half, day_price: day });
    }
    await api("POST", `/admin/rooms/${room.id}/hours`, body);
    say(HOURLY_STRINGS.saved);
    await openRooms();
  }), { className: "cb-primary" });
  const row = el("tr", {}, el("td", { colSpan: 4 }, el("details", {},
    el("summary", { textContent: HOURLY_STRINGS.title }),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(HOURLY_STRINGS.enabled, f.enabled), labelled(HOURLY_STRINGS.step, f.step),
      labelled(HOURLY_STRINGS.min, f.min), labelled(HOURLY_STRINGS.max, f.max), labelled(HOURLY_STRINGS.buffer, f.buffer),
      labelled(HOURLY_STRINGS.lead, f.lead), labelled(HOURLY_STRINGS.horizon, f.horizon),
      labelled(`${HOURLY_STRINGS.hourPrice} (${meta.currency})`, f.hour), labelled(HOURLY_STRINGS.halfDayPrice, f.half), labelled(HOURLY_STRINGS.dayPrice, f.day),
      labelled(HOURLY_STRINGS.cancelWindow, f.cancel), labelled(HOURLY_STRINGS.entry, f.entry)),
    p(isOwner ? HOURLY_STRINGS.capHint : HOURLY_STRINGS.ownerPrices, "cb-muted"), p(`${HOURLY_STRINGS.cancelHint} ${HOURLY_STRINGS.entryHint}`, "cb-muted"),
    el("h3", { textContent: HOURLY_STRINGS.hours }), windows.box, save)));
  roomRow.after(row);
  return row;
}
