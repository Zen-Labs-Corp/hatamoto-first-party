// Stay booking admin page, Check-in tab: the arrivals of a day, the
// registration card, "Show full numbers" and the register export. It runs in a
// sandboxed iframe and reaches the plugin only through the hatamoto bridge.
// Text is set with textContent, never as markup. The frame cannot download or
// print, so the print and export addresses are shown in a field to copy.
// Everything below is private to CheckinTab: ui/app.js has its own BASE, el, api, say and statusLabel.
const CheckinTab = (() => {
const BASE = "/api/v1/p/stay-booking";
const STATUS_LABELS = { none: "None", partial: "Started", done: "Done" };

// statusLabel is the text of a check-in status.
function statusLabel(s) { return STATUS_LABELS[s] || STATUS_LABELS.none; }

// printPath is the address of a card's print view.
function printPath(id) { return `${BASE}/admin/checkin/${encodeURIComponent(id)}?format=print`; }

// exportPath is the address of the register export of a day and preset.
function exportPath(date, preset) {
  return `${BASE}/admin/exports/checkin.csv?date=${encodeURIComponent(date)}&preset=${encodeURIComponent(preset)}`;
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

// cardModel is the text the card shows for the card JSON the server sends.
function cardModel(c) {
  return {
    title: `${c.code} · ${statusLabel(c.status)}`,
    stay: [c.stay, c.nights ? `${c.nights} nights` : "", c.room, c.unit, c.arrival_time ? `arrives ~${c.arrival_time}` : "",
      c.car_plate ? `car ${c.car_plate}` : "", c.requests].filter(Boolean).join(" · "),
    guests: (c.guests || []).map(guestLines),
    sign: c.signed_name ? `Signed: ${c.signed_name}` : "Not signed",
    retention: c.id_deleted_at ? `ID details deleted on ${c.id_deleted_at}`
      : c.deletes_on ? `ID details are deleted automatically on ${c.deletes_on}` : "",
    canReveal: (c.guests || []).some((g) => (g.fields || []).length > 0),
    qr: typeof c.qr === "string" && c.qr.startsWith("data:image/png;base64,") ? c.qr : "",
  };
}

let open = () => {};
if (typeof document !== "undefined" && document.querySelector("#ck-load")) {
  const q = (sel) => document.querySelector(sel);
  const state = { id: "", role: "", preset: "", date: "" };

  const el = (tag, props = {}, ...kids) => {
    const node = Object.assign(document.createElement(tag), props);
    for (const kid of kids) node.append(kid);
    return node;
  };
  const say = (msg, isError) => {
    const n = q("#ck-notice");
    n.textContent = msg;
    n.classList.toggle("error", Boolean(isError));
    n.hidden = !msg;
  };
  const api = async (method, path, body, query) => {
    const res = await hatamoto.route(method, path, body ?? null, query);
    let data = {};
    try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
    if (res.status >= 400) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  };
  const run = async (fn) => {
    try { return await fn(); } catch (e) { say(e.message, true); return undefined; }
  };
  const copyOnClick = (node) => node.addEventListener("click", () => {
    node.select();
    try {
      say(document.execCommand("copy") ? "Copied. If it did not work, press Ctrl+C." : "Selected. Press Ctrl+C to copy.");
    } catch { say("Selected. Press Ctrl+C to copy."); }
  });

  const renderGuests = (lines) => {
    const box = q("#ck-guests");
    box.replaceChildren();
    for (const guest of lines) {
      const div = el("div", { className: "guest" });
      for (const line of guest) div.append(el("div", { textContent: line }));
      box.append(div);
    }
  };

  const showCard = async (id) => {
    const c = await run(() => api("GET", `/admin/checkin/${encodeURIComponent(id)}`));
    if (!c) return;
    const m = cardModel(c);
    state.id = String(id);
    q("#ck-card").hidden = false;
    q("#ck-title").textContent = m.title;
    q("#ck-stay").textContent = m.stay;
    renderGuests(m.guests);
    q("#ck-sign").textContent = m.sign;
    q("#ck-retention").textContent = m.retention;
    q("#ck-reveal").hidden = !m.canReveal;
    const qr = q("#ck-qr");
    qr.hidden = !m.qr;
    if (m.qr) qr.src = m.qr;
    q("#ck-print").value = printPath(id);
  };

  const reveal = async () => {
    if (!state.id) return;
    const data = await run(() => api("POST", `/admin/checkin/${encodeURIComponent(state.id)}/reveal`));
    if (!data) return;
    renderGuests((data.guests || []).map(guestLines));
    q("#ck-reveal").hidden = true;
  };

  const rowFor = (a) => {
    const open = el("button", { type: "button", textContent: "Card" });
    open.addEventListener("click", () => showCard(a.id));
    return el("tr", {},
      el("td", { textContent: a.code }), el("td", { textContent: a.guest || "" }),
      el("td", { textContent: [a.room, a.unit].filter(Boolean).join(" ") }),
      el("td", {}, el("span", { className: `badge ${a.status}`, textContent: statusLabel(a.status) })),
      el("td", {}, open));
  };

  const loadArrivals = async () => {
    const date = q("#ck-date").value;
    const data = await run(() => api("GET", "/admin/checkin", null, date ? { date } : undefined));
    if (!data) return;
    const s = data.settings || {};
    Object.assign(state, { role: data.role, date: data.date, preset: s.preset });
    q("#ck-date").value = data.date;
    const arrivals = data.arrivals || [];
    q("#ck-rows").replaceChildren(...arrivals.map(rowFor));
    q("#ck-table").hidden = !arrivals.length;
    q("#ck-empty").hidden = arrivals.length > 0;
    q("#ck-settings").textContent = `Registration: ${s.preset || "off"}, link sent ${s.days_before} days before arrival, ID details kept ${s.retention_days} days. Change these on the Settings tab.`;
    const owner = data.role === "owner" && s.preset && s.preset !== "off";
    q("#ck-export").hidden = !owner;
    if (owner) q("#ck-csv").value = exportPath(data.date, s.preset);
  };

  // open is called by ui/app.js when the Check-in tab or a booking's card button is used.
  open = (id) => {
    if (!state.date) loadArrivals();
    if (id) showCard(id);
  };
  copyOnClick(q("#ck-print"));
  copyOnClick(q("#ck-csv"));
  q("#ck-load").addEventListener("click", loadArrivals);
  q("#ck-reveal").addEventListener("click", reveal);
  q("#ck-close").addEventListener("click", () => { q("#ck-card").hidden = true; state.id = ""; });
}

return { statusLabel, printPath, exportPath, guestLines, cardModel, open: (id) => open(id) };
})();

if (typeof module !== "undefined") module.exports = CheckinTab;
