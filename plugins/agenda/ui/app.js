// Agenda admin page: clashes and the grid of sessions by day and room, and the
// Proposals tab where reviewers score proposals. It runs in a sandboxed iframe
// and reaches the plugin only through the hatamoto bridge. It never changes a
// session; it saves review scores, team comments and the owner's "Show
// speaker". Text is set with textContent.
const $ = (sel) => document.querySelector(sel);

function el(tag, props = {}, ...kids) {
  const node = Object.assign(document.createElement(tag), props);
  for (const kid of kids) node.append(kid);
  return node;
}

// show sets the text of a line and hides the line when it is empty.
function show(selector, msg) {
  const n = $(selector);
  n.textContent = msg;
  n.hidden = !msg;
}

async function api(method, path, query, body) {
  const res = await hatamoto.route(method, path, body ?? null, query);
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  if (res.status === 403) throw new Error("not allowed");
  if (res.status >= 400) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

const state = { data: null, day: "" };

function plural(n, one, many) {
  return `${n} ${n === 1 ? one : many}`;
}

function renderClashes(clashes) {
  $("#clash-title").textContent = clashes.length ? plural(clashes.length, "clash", "clashes") : "No clashes";
  const list = $("#clash-list");
  list.replaceChildren(...clashes.map((c) => el("li", { textContent: c.text })));
}

function renderDays(days) {
  const nav = $("#days");
  nav.hidden = days.length === 0;
  nav.replaceChildren(...days.map((d) => {
    const b = el("button", { type: "button", textContent: d.label });
    b.classList.toggle("on", d.day === state.day);
    b.addEventListener("click", () => { state.day = d.day; render(); });
    return b;
  }));
}

function cellText(list) {
  return list.map((s) => s.title).join(" · ");
}

function renderGrid(data) {
  const rooms = data.rooms.slice();
  const sessions = data.sessions.filter((s) => s.day === state.day);
  const unroomed = sessions.some((s) => s.room === "" && s.kind !== "break");

  const head = el("tr", {}, el("th", { textContent: "" }));
  for (const r of rooms) {
    const th = el("th", { textContent: r.name });
    if (!r.listed) th.append(el("span", { className: "tag", textContent: "not in Settings > Rooms" }));
    head.append(th);
  }
  if (unroomed) head.append(el("th", { textContent: "No room" }));
  $("#grid-head").replaceChildren(head);

  const columns = rooms.map((r) => r.name);
  if (unroomed) columns.push("");
  const times = [...new Set(sessions.map((s) => s.start))].sort();
  const rows = [];
  for (const t of times) {
    const at = sessions.filter((s) => s.start === t);
    const breaks = at.filter((s) => s.kind === "break");
    if (breaks.length) {
      rows.push(el("tr", { className: "break" },
        el("td", { className: "time", textContent: t }),
        el("td", { colSpan: columns.length, textContent: cellText(breaks) })));
    }
    const talks = at.filter((s) => s.kind !== "break");
    if (!talks.length) continue;
    const tr = el("tr", {}, el("td", { className: "time", textContent: t }));
    for (const room of columns) {
      const here = talks.filter((s) => s.room === room);
      const running = sessions.some((s) => s.kind !== "break" && s.room === room && s.start < t && s.end > t);
      let text = "-";
      if (here.length) text = cellText(here);
      else if (running) text = "(continues)";
      tr.append(el("td", { textContent: text, className: here.length ? "" : "muted" }));
    }
    rows.push(tr);
  }
  $("#grid-rows").replaceChildren(...rows);
}

function render() {
  const data = state.data;
  renderClashes(data.clashes);
  renderDays(data.days);
  $("#grid-wrap").hidden = !state.day;
  if (state.day) renderGrid(data);

  let empty = "";
  if (data.error) empty = data.error;
  else if (data.sessions.length === 0) empty = "No sessions yet. Add entries of the session type in Content.";
  show("#state", empty);
  show("#unscheduled", data.unscheduled > 0 ? `${plural(data.unscheduled, "session has", "sessions have")} no day or time yet.` : "");
  $("#capped").hidden = !data.capped;
  show("#tz", data.tz_warning ? `Time zone is ${data.time_zone || "UTC"}. Set it in Settings > Time zone.` : "");
}

async function load() {
  try {
    const data = await api("GET", "/admin/overview");
    data.days = data.days || [];
    data.rooms = data.rooms || [];
    data.sessions = data.sessions || [];
    data.clashes = data.clashes || [];
    state.data = data;
    if (!data.days.some((d) => d.day === state.day)) state.day = data.days.length ? data.days[0].day : "";
    show("#notice", "");
    render();
  } catch (err) {
    show("#notice", err.message);
  }
}

// Proposals tab.
const VIEWS = [["all", "All"], ["review", "To review"], ["shortlist", "Shortlist"], ["accepted", "Accepted"], ["waitlisted", "Waitlist"]];
const STATUSES = ["submitted", "accepted", "waitlisted", "declined", "confirmed", "cancelled"];
const pq = { view: "all", track: "", format: "", status: "" };
let plist = null, cur = null, proposalsLoaded = false, revealArmed = false;

function switchTab(name) {
  for (const t of ["agenda", "proposals"]) {
    $("#panel-" + t).hidden = t !== name;
    $("#tab-" + t).classList.toggle("on", t === name);
  }
  $("#help").hidden = name !== "agenda";
  if (name === "proposals" && !proposalsLoaded) {
    proposalsLoaded = true;
    loadProposals();
  }
}

function fillSelect(selector, label, values, current) {
  const sel = $(selector);
  sel.replaceChildren(el("option", { value: "", textContent: label }),
    ...values.map((v) => el("option", { value: v, textContent: v })));
  sel.value = values.includes(current) ? current : "";
}

async function loadProposals() {
  try {
    plist = await api("GET", "/admin/proposals", pq);
    show("#notice", "");
    renderProposals();
  } catch (err) {
    show("#notice", err.message);
  }
}

function renderProposals() {
  $("#anon").hidden = !plist.anonymous;
  const counts = plist.counts || {};
  $("#views").replaceChildren(...VIEWS.map(([key, label]) => {
    const b = el("button", { type: "button", textContent: `${label} ${counts[key] ?? 0}` });
    b.classList.toggle("on", pq.view === key);
    if (pq.view === key) b.setAttribute("aria-current", "true");
    b.addEventListener("click", () => { pq.view = key; loadProposals(); });
    return b;
  }));
  fillSelect("#f-track", "All tracks", plist.tracks || [], pq.track);
  fillSelect("#f-format", "All formats", plist.formats || [], pq.format);
  fillSelect("#f-status", "All statuses", STATUSES, pq.status);

  const rows = plist.proposals || [];
  $("#p-rows").replaceChildren(...rows.map((p) => {
    const open = el("button", { type: "button", textContent: p.title });
    open.addEventListener("click", () => openProposal(p.id));
    const who = p.speaker ? p.speaker.name : plist.anonymous ? "speaker hidden" : "";
    const sub = [p.track, who].filter(Boolean).join(" · ");
    return el("tr", {},
      el("td", {}, open, el("br"), el("span", { className: "muted", textContent: sub })),
      el("td", { textContent: p.format }),
      el("td", { textContent: p.mean == null ? "–" : p.mean.toFixed(1) }),
      el("td", { className: p.few_reviews ? "few" : "", textContent: String(p.reviews) }));
  }));
  let empty = "";
  if (plist.error) empty = plist.error;
  else if (rows.length === 0) empty = pq.view === "all" && !pq.track && !pq.format && !pq.status ? "No proposals yet." : "No proposals match these filters.";
  show("#p-state", empty);
  $("#p-table").hidden = rows.length === 0;
  $("#p-capped").hidden = !plist.capped;
}

function dateOf(iso) {
  return String(iso || "").slice(0, 10);
}

function speakerBlock(sp) {
  if (!sp) return [];
  const lines = [el("p", {}, el("strong", { textContent: sp.name }))];
  if (sp.email) lines.push(el("p", { className: "muted", textContent: sp.email }));
  if (sp.bio) lines.push(el("p", { textContent: sp.bio }));
  if (sp.links && sp.links.length) lines.push(el("p", { className: "muted", textContent: sp.links.join(" ") }));
  return lines;
}

function renderCriteria(d) {
  $("#r-criteria").replaceChildren(...d.criteria.map((name, i) => {
    const scale = el("div", { className: "scale" });
    for (let v = 1; v <= 5; v++) {
      const id = `c${i}-${v}`;
      scale.append(
        el("input", { type: "radio", name: "c" + i, id, value: String(v), checked: d.mine && d.mine[name] === v }),
        el("label", { htmlFor: id, textContent: String(v) }));
    }
    return el("fieldset", {}, el("legend", { textContent: name }), scale);
  }));
}

async function openProposal(id) {
  let d;
  try {
    d = await api("GET", "/admin/proposal/" + id);
  } catch (err) {
    show("#notice", err.message);
    return;
  }
  show("#notice", "");
  cur = d;
  revealArmed = false;
  $("#p-detail").hidden = false;
  $("#d-title").textContent = d.title;
  $("#d-meta").textContent = [d.format, d.level, d.track, d.status].filter(Boolean).join(" · ");
  $("#d-speaker").replaceChildren(...speakerBlock(d.speaker));
  show("#d-revealed", d.revealed ? `Speaker shown by ${d.revealed.by} on ${dateOf(d.revealed.at)}` : "");
  const btn = $("#reveal");
  btn.textContent = "Show speaker";
  btn.hidden = !(d.role === "owner" && d.anonymous && !d.revealed);
  $("#d-abstract").textContent = d.abstract;
  $("#d-notes").textContent = d.notes || "None.";
  $("#d-scores").replaceChildren(...(d.means || []).map((m) => el("li", {
    textContent: `${m.criterion}: ${m.mean == null ? "–" : m.mean.toFixed(1)} (${plural(m.n, "score", "scores")})`,
  })));
  $("#d-comments").replaceChildren(...(d.comments || []).map((c) => el("li", {
    textContent: `${c.author}, ${dateOf(c.created_at)}: ${c.body}`,
  })));
  renderCriteria(d);
  $("#r-comment").value = "";
  show("#r-state", "");
  $("#d-title").scrollIntoView?.();
}

function reviewState(msg, ok) {
  show("#r-state", msg);
  $("#r-state").classList.toggle("ok", !!ok);
}

async function saveReview(ev) {
  ev.preventDefault();
  if (!cur) return;
  const scores = {};
  cur.criteria.forEach((name, i) => {
    const on = document.querySelector(`input[name="c${i}"]:checked`);
    if (on) scores[name] = Number(on.value);
  });
  if (Object.keys(scores).length !== cur.criteria.length) {
    reviewState("Score every criterion.");
    return;
  }
  const body = $("#r-comment").value.trim();
  try {
    await api("POST", "/admin/score", null, { proposal_id: cur.id, scores });
    if (body) await api("POST", "/admin/comment", null, { proposal_id: cur.id, body });
  } catch (err) {
    reviewState(err.message);
    return;
  }
  const order = (plist.proposals || []).map((p) => p.id);
  const next = order[order.indexOf(cur.id) + 1];
  await loadProposals();
  if (next) await openProposal(next);
  else reviewState("Saved. That was the last proposal in this list.", true);
}

async function reveal() {
  if (!cur) return;
  if (!revealArmed) {
    revealArmed = true;
    $("#reveal").textContent = "Press again to show the speaker";
    return;
  }
  try {
    await api("POST", "/admin/reveal", null, { proposal_id: cur.id });
  } catch (err) {
    reviewState(err.message);
    return;
  }
  await openProposal(cur.id);
  await loadProposals();
}

async function downloadCSV() {
  if (typeof hatamoto.download !== "function") {
    show("#notice", "This admin is too old to download files.");
    return;
  }
  try {
    await hatamoto.download({ path: "/admin/proposals.csv" });
  } catch (err) {
    show("#notice", err.message);
  }
}

for (const [sel, key] of [["#f-track", "track"], ["#f-format", "format"], ["#f-status", "status"]]) {
  $(sel).addEventListener("change", (ev) => { pq[key] = ev.target.value; loadProposals(); });
}
$("#tab-agenda").addEventListener("click", () => switchTab("agenda"));
$("#tab-proposals").addEventListener("click", () => switchTab("proposals"));
$("#review").addEventListener("submit", saveReview);
$("#reveal").addEventListener("click", reveal);
$("#csv").addEventListener("click", downloadCSV);

hatamoto.ready.then(load);
