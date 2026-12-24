// Agenda admin page: clashes and the grid of sessions by day and room. It runs
// in a sandboxed iframe and reaches the plugin only through the hatamoto
// bridge. It only reads; nothing here changes a session. Text is set with
// textContent.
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

async function api(method, path, query) {
  const res = await hatamoto.route(method, path, null, query);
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

hatamoto.ready.then(load);
