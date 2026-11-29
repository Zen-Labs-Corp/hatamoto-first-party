// Stay booking admin page, Check-in tab: the arrivals of a day, the
// registration card, "Show full numbers" and the register export. It runs in a
// sandboxed iframe and reaches the plugin only through the hatamoto bridge.
// Text is set with textContent, never as markup. The frame is sandboxed with
// allow-scripts only: it cannot download, open a window or reliably print, and
// core's /api/v1 does not read the admin session. So the print view and the
// export are fetched through the bridge and shown in the page: the card in a
// print layout (print the page from the browser), the CSV in a box to copy.
// Everything below is private to CheckinTab: ui/app.js has its own BASE, el, api, say and statusLabel.
const CheckinTab = (() => {
const STATUS_LABELS = { none: "None", partial: "Started", done: "Done" };

// statusLabel is the text of a check-in status.
function statusLabel(s) { return STATUS_LABELS[s] || STATUS_LABELS.none; }

// registerNotice is the message under a register shown for date.
const registerNotice = (date) => `Register for ${date} ready. Copy it (Ctrl+C) and paste it into a spreadsheet or a file named .csv.`;

// failText is the message of a failed bridge reply: the JSON "error" of the
// body when there is one, else the status.
function failText(res) {
  try {
    const e = JSON.parse(res.body || "{}").error;
    if (typeof e === "string" && e) return e;
  } catch { /* not JSON */ }
  return `HTTP ${res.status}`;
}

// cardPath is the plugin route of a card; its print view adds printQuery.
function cardPath(id) { return `/admin/checkin/${encodeURIComponent(id)}`; }
const printQuery = { format: "print" };

// exportPath is the plugin route of the register export; exportQuery its query.
const exportPath = "/admin/exports/checkin.csv";
function exportQuery(date, preset) { return { date, preset }; }

// printParts picks what the print view shows out of the page the plugin sends:
// the elements of its <main>, as plain elements without scripts, styles,
// links or attributes other than a class, so nothing in it can run.
function printParts(doc) {
  const keep = new Set(["H1", "H2", "P", "DIV", "STRONG", "SPAN"]);
  const walk = (node, make) => {
    const out = [];
    for (const n of node.childNodes) {
      if (n.nodeType === 3) out.push(make("#text", n.textContent, ""));
      else if (n.nodeType === 1 && keep.has(n.tagName)) out.push(make(n.tagName, walk(n, make), n.getAttribute("class") || ""));
    }
    return out;
  };
  const main = doc.querySelector("main");
  return main ? walk(main, (tag, kids, cls) => ({ tag, kids, cls })) : [];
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
    if (res.status >= 400) throw new Error(failText(res));
    try { return JSON.parse(res.body || "{}"); } catch { return {}; }
  };
  const run = async (fn) => {
    try { return await fn(); } catch (e) { say(e.message, true); return undefined; }
  };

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
    closePrint();
  };

  const reveal = async () => {
    if (!state.id) return;
    const data = await run(() => api("POST", `/admin/checkin/${encodeURIComponent(state.id)}/reveal`));
    if (!data) return;
    renderGuests((data.guests || []).map(guestLines));
    q("#ck-reveal").hidden = true;
  };

  const toNode = (p) => p.tag === "#text" ? document.createTextNode(p.kids)
    : el(p.tag.toLowerCase(), p.cls ? { className: p.cls } : {}, ...p.kids.map(toNode));

  const closePrint = () => {
    q("#ck-printview").hidden = true;
    document.body.classList.remove("printing");
  };

  // showPrint fetches the print page through the bridge and shows its card in
  // the page. The frame is sandboxed without allow-modals, so it cannot open a
  // print dialog itself: the owner prints with the browser menu.
  const showPrint = async () => {
    if (!state.id) return;
    const res = await run(async () => {
      const r = await hatamoto.route("GET", cardPath(state.id), null, printQuery);
      if (r.status >= 400) throw new Error(failText(r));
      return r;
    });
    if (!res) return;
    const parts = printParts(new DOMParser().parseFromString(res.body || "", "text/html"));
    q("#ck-printbody").replaceChildren(...parts.map(toNode));
    q("#ck-printview").hidden = false;
    document.body.classList.add("printing");
    q("#ck-printview").scrollIntoView();
  };

  // showExport fetches the register CSV through the bridge into a box to copy.
  const showExport = async () => {
    const res = await run(async () => {
      const r = await hatamoto.route("GET", exportPath, null, exportQuery(state.date, state.preset));
      if (r.status >= 400) throw new Error(failText(r));
      return r;
    });
    if (!res) return;
    const box = q("#ck-csv");
    box.value = res.body || "";
    box.hidden = false;
    box.select();
    say(registerNotice(state.date));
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
    // The register box and the print view belong to the day they were made for.
    q("#ck-csv").value = "";
    q("#ck-csv").hidden = true;
    closePrint();
  };

  // open is called by ui/app.js when the Check-in tab or a booking's card button is used.
  open = (id) => {
    const loaded = state.date ? undefined : loadArrivals();
    if (id) showCard(id);
    return loaded;
  };
  q("#ck-print").addEventListener("click", showPrint);
  q("#ck-printclose").addEventListener("click", closePrint);
  q("#ck-getcsv").addEventListener("click", showExport);
  q("#ck-load").addEventListener("click", loadArrivals);
  q("#ck-reveal").addEventListener("click", reveal);
  q("#ck-close").addEventListener("click", () => { q("#ck-card").hidden = true; state.id = ""; });
}

return { statusLabel, cardPath, printQuery, exportPath, exportQuery, printParts, guestLines, cardModel, registerNotice, failText, open: (id) => open(id) };
})();

if (typeof module !== "undefined") module.exports = CheckinTab;
