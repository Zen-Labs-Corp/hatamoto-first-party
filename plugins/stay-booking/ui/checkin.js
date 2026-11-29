// Check-in desk of the admin page: the arrivals of a day, the registration
// card, "Show full numbers" and the register export. Loaded after app.js and
// uses its helpers (el, api, run, say, button, copyField, p, th, cell,
// scrolling, BASE). Text is set with textContent, never as markup. The frame
// cannot download or print, so the print and export addresses are shown in a
// field to copy.
const CHECKIN_STATUS_TEXT = { none: "Not started", partial: "Started", done: "Checked in" };
const REGISTER_PRESETS = [["es", "Spain"], ["it", "Italy"], ["pt", "Portugal"], ["de", "Germany"], ["basic", "Basic"]];

const desk = { id: "", role: "", preset: "", date: "" };

// checkinStatusText is the badge text of a check-in status.
function checkinStatusText(s) { return CHECKIN_STATUS_TEXT[s] || CHECKIN_STATUS_TEXT.none; }

// printPath is the address of a card's print view.
function printPath(id) { return `${BASE}/admin/checkin/${encodeURIComponent(id)}?format=print`; }

// registerCsvPath is the address of the register export of a preset and day.
function registerCsvPath(preset, date) {
  return `${BASE}/admin/exports/checkin.csv?preset=${encodeURIComponent(preset)}&date=${encodeURIComponent(date)}`;
}

// guestLines turns a card guest into the lines shown for it.
function guestLines(g) {
  if (g.deleted) return [`Guest ${g.no}: ID details deleted`];
  const head = [g.name, g.nationality, g.birth_date].filter(Boolean).join(" · ");
  const lines = [`Guest ${g.no}: ${head}`];
  for (const f of g.fields || []) lines.push(`${f.label}: ${f.value}`);
  if (g.note) lines.push(g.note);
  return lines;
}

function deskGuests(guests) {
  return (guests || []).map((g) => el("div", { className: "guest" }, ...guestLines(g).map((line) => el("div", { textContent: line }))));
}

function deskCard(c, box) {
  const guests = el("div", {}, ...deskGuests(c.guests));
  const reveal = button("Show full numbers", async () => {
    const data = await run(() => api("POST", `/admin/checkin/${encodeURIComponent(desk.id)}/reveal`));
    if (!data) return;
    guests.replaceChildren(...deskGuests(data.guests));
    reveal.hidden = true;
  });
  reveal.hidden = !(c.guests || []).some((g) => (g.fields || []).length > 0);
  const stay = [c.stay, c.nights ? `${c.nights} nights` : "", c.room, c.unit, c.arrival_time ? `arrives ~${c.arrival_time}` : "",
    c.car_plate ? `car ${c.car_plate}` : "", c.requests].filter(Boolean).join(" · ");
  const retention = c.id_deleted_at ? `ID details deleted on ${c.id_deleted_at}`
    : c.deletes_on ? `ID details are deleted automatically on ${c.deletes_on}` : "";
  box.hidden = false;
  box.replaceChildren(el("h3", { textContent: `${c.code} · ${checkinStatusText(c.status)}` }), p(stay), guests,
    p(c.signed_name ? `Signed: ${c.signed_name}` : "Not signed"), p(retention, "muted"),
    el("div", { className: "row" }, reveal, button("Close", () => { box.hidden = true; desk.id = ""; })),
    p("To print, copy the address and open it in a new tab, then use the browser's print.", "muted"),
    copyField(printPath(desk.id)));
}

async function openDeskCard(id, box) {
  const c = await run(() => api("GET", `/admin/checkin/${encodeURIComponent(id)}`));
  if (!c) return;
  desk.id = String(id);
  deskCard(c, box);
}

function deskRow(a, box) {
  return el("tr", {}, cell(a.code), cell(a.guest || ""), cell([a.room, a.unit].filter(Boolean).join(" ")),
    cell(el("span", { className: `badge ${a.status}`, textContent: checkinStatusText(a.status) })),
    cell(button("Card", () => openDeskCard(a.id, box))));
}

function deskExport(settings) {
  const preset = el("select");
  for (const [v, label] of REGISTER_PRESETS) preset.append(el("option", { value: v, textContent: label }));
  if (settings.preset) preset.value = settings.preset;
  const csv = copyField("");
  const show = () => { csv.value = registerCsvPath(preset.value, desk.date); };
  preset.addEventListener("change", show);
  show();
  return el("div", {}, el("h3", { textContent: "Export for the police register" }),
    p("Owner only. Copy the address and open it in a new tab.", "muted"),
    el("div", { className: "row" }, labelled("Country", preset)), csv);
}

// openCheckinDesk draws the Check-in tab for the date (default: the server's today).
async function openCheckinDesk(date) {
  const data = await run(() => api("GET", "/admin/checkin", null, date ? { date } : undefined));
  if (!data) return;
  Object.assign(desk, { role: data.role, date: data.date, preset: data.settings && data.settings.preset });
  const s = data.settings || {};
  const day = el("input", { type: "date", value: data.date });
  const box = el("article", { hidden: true });
  const arrivals = data.arrivals || [];
  const table = el("table", {}, el("thead", {}, el("tr", {}, ...["Booking", "Guest", "Room", "Check-in", ""].map((h) => th(h)))),
    el("tbody", {}, ...arrivals.map((a) => deskRow(a, box))));
  const out = [el("h2", { textContent: "Check-in" }),
    el("div", { className: "row" }, labelled("Arrivals on", day), button("Show", () => openCheckinDesk(day.value))),
    p(`Registration: ${s.preset || "off"}, invitation ${s.days_before} days before arrival, ID details kept ${s.retention_days} days. Change these in the plugin settings.`, "muted"),
    arrivals.length ? scrolling(table) : p("No arrivals on this day.", "muted"), box];
  if (data.role === "owner" && s.preset && s.preset !== "off") out.push(deskExport(s));
  $("#panel-checkin").replaceChildren(...out);
}

if (typeof module !== "undefined") {
  module.exports = { checkinStatusText, printPath, registerCsvPath, guestLines };
}
