// Tables tab: the table of a division as the site prints it, points
// deductions, and a typed-in table for when the results are kept elsewhere.
// app.js mounts it with the shared helpers. Text is set with textContent or
// value, never as markup.

const FX_MAX_MANUAL_ROWS = 40;
const FX_COLUMNS = ["position", "team", "played", "won", "drawn", "lost", "goals_for", "goals_against", "points"];
const FX_HEADS = ["#", "Team", "P", "W", "D", "L", "F", "A", "Pts"];

// ---- Pure helpers (also run by node)

// gdLabel prints a goal difference: +14, 0, -3.
function gdLabel(n) { return n > 0 ? `+${n}` : String(n); }

// parsePasted reads lines of "position, team, P, W, D, L, F, A, Pts" separated
// by tabs or commas (a line without the position column is numbered by its
// order). A first line whose numbers are not numbers is a header and skipped.
// It returns the rows, or {error} naming the line.
function parsePasted(text) {
  const rows = [];
  const lines = String(text ?? "").split(/\r?\n/);
  const isNum = (c) => /^-?\d+$/.test(c);
  for (let i = 0; i < lines.length; i++) {
    if (!lines[i].trim()) continue;
    const cells = lines[i].split(lines[i].includes("\t") ? "\t" : ",").map((c) => c.trim());
    const withPos = cells.length === FX_COLUMNS.length;
    if (!withPos && cells.length !== FX_COLUMNS.length - 1) return { error: `Line ${i + 1}: expected 8 or 9 columns.` };
    const team = withPos ? cells[1] : cells[0];
    const nums = withPos ? [cells[0], ...cells.slice(2)] : cells.slice(1);
    if (rows.length === 0 && !nums.some(isNum)) continue;
    if (!nums.every(isNum)) return { error: `Line ${i + 1}: a number is not a number.` };
    if (!team) return { error: `Line ${i + 1}: the team name is empty.` };
    const values = nums.map(Number);
    if (!withPos) values.unshift(rows.length + 1);
    const [position, ...rest] = values;
    rows.push({ position, team, played: rest[0], won: rest[1], drawn: rest[2], lost: rest[3], goals_for: rest[4], goals_against: rest[5], points: rest[6] });
    if (rows.length > FX_MAX_MANUAL_ROWS) return { error: `A table has up to ${FX_MAX_MANUAL_ROWS} rows.` };
  }
  return rows;
}

// manualBody is the POST body that saves a typed-in table; no rows goes back
// to the computed table.
function manualBody(divisionId, date, rows) {
  return { division_id: divisionId, updated_on: date, rows };
}

// ---- The tab

function mountTables(panel, fx) {
  const { api, el, say, run, button, confirmButton, labelled, th, select, state } = fx;
  const body = el("div");
  panel.append(body);
  let division = 0;

  async function load() {
    const list = await run(() => api("GET", "/admin/tables", null, { season: state.season }));
    if (!list) return;
    const divisions = list.divisions || [];
    body.replaceChildren();
    if (!divisions.length) { body.append(fx.p("Add a division to see its table.", "fx-muted")); return; }
    if (!divisions.some((d) => d.id === division)) division = divisions[0].id;
    const pick = select(divisions.map((d) => [d.id, d.title]), division);
    pick.addEventListener("change", async () => { division = Number(pick.value); await show(); });
    body.append(el("div", { className: "fx-row" }, labelled("Division", pick)));
    body.append(el("div", { id: "tables-view" }));
    await show();
  }

  async function show() {
    const view = body.querySelector("#tables-view");
    const data = await run(() => api("GET", "/admin/tables", null, { division }));
    if (!data) return;
    view.replaceChildren(preview(data), deductions(data), manualEditor(data));
  }

  function preview(data) {
    const t = data.table;
    const tbody = el("tbody");
    for (const r of t.rows || []) {
      tbody.append(el("tr", {}, ...[r.pos, r.team, r.p, r.w, r.d, r.l, r.f, r.a, r.gd, r.pts].map((v) => el("td", { textContent: String(v) }))));
    }
    if (!(t.rows || []).length) tbody.append(el("tr", {}, el("td", { colSpan: 10, className: "fx-muted", textContent: "No results yet." })));
    const note = t.manual ? `Typed-in table, last updated ${t.updated}.` : "Worked out from the results.";
    return el("div", {}, el("p", { className: "fx-headline", textContent: t.title }), fx.p(note, "fx-muted"),
      el("div", { className: "fx-scroll" }, el("table", {},
        el("thead", {}, el("tr", {}, ...["#", "Team", "P", "W", "D", "L", "F", "A", "GD", "Pts"].map(th))), tbody)));
  }

  function deductions(data) {
    const box = el("div", { className: "fx-box" }, el("p", { className: "fx-headline", textContent: "Points deducted" }));
    const list = el("ul");
    for (const d of data.deductions || []) {
      const row = el("li", {}, `${d.side}: ${d.points} ${d.points === 1 ? "point" : "points"}${d.reason ? `, ${d.reason}` : ""} `);
      row.append(confirmButton("Remove", "Click again to remove", "This takes the deduction off the table.", async () => {
        const out = await run(() => api("POST", "/admin/deductions", { id: d.id, remove: true }));
        if (!out) return;
        say("Deduction removed.");
        await show();
      }));
      list.append(row);
    }
    if (!(data.deductions || []).length) list.append(el("li", { className: "fx-muted", textContent: "None." }));
    const sides = select((data.table.sides || []).map((x) => [x.id, x.name]), "");
    const points = el("input", { type: "number", min: 1, max: 999, step: 1 });
    const reason = el("input", { type: "text", maxLength: 200 });
    const add = button("Add deduction", async () => {
      const out = await run(() => api("POST", "/admin/deductions", {
        competition_id: data.table.competition_id, side_id: Number(sides.value), points: Number(points.value), reason: reason.value,
      }));
      if (!out) return;
      say("Deduction added.");
      await show();
    }, { className: "fx-primary" });
    box.append(list, el("div", { className: "fx-row" }, labelled("Team", sides), labelled("Points", points), labelled("Reason", reason), add));
    return box;
  }

  function manualEditor(data) {
    const box = el("div", { className: "fx-box" }, el("p", { className: "fx-headline", textContent: "Manual table" }));
    const date = el("input", { type: "date", value: data.table.updated || new Date().toISOString().slice(0, 10) });
    const rows = (data.manual_rows || []).map((r) => ({ position: r.pos, team: r.team, played: r.p, won: r.w, drawn: r.d, lost: r.l, goals_for: r.f, goals_against: r.a, points: r.pts }));
    const grid = el("div", { className: "fx-scroll" });
    const paste = el("textarea", { className: "fx-wide", rows: 4, placeholder: "Paste lines: position, team, P, W, D, L, F, A, Pts" });

    function draw() {
      const tbody = el("tbody");
      rows.forEach((r, i) => {
        const tr = el("tr");
        FX_COLUMNS.forEach((k) => {
          const input = el("input", { type: k === "team" ? "text" : "number", value: String(r[k] ?? ""), size: k === "team" ? 18 : 4 });
          input.addEventListener("input", () => { r[k] = k === "team" ? input.value : Number(input.value); });
          tr.append(el("td", {}, input));
        });
        tr.append(el("td", {}, button("Remove", () => { rows.splice(i, 1); draw(); })));
        tbody.append(tr);
      });
      grid.replaceChildren(el("table", {}, el("thead", {}, el("tr", {}, ...FX_HEADS.map(th), th(""))), tbody));
    }
    draw();

    const actions = el("div", { className: "fx-row" });
    actions.append(
      button("Add row", () => { rows.push({ position: rows.length + 1, team: "", played: 0, won: 0, drawn: 0, lost: 0, goals_for: 0, goals_against: 0, points: 0 }); draw(); }),
      button("Use pasted lines", () => {
        const parsed = parsePasted(paste.value);
        if (parsed.error) { say(parsed.error, true); return; }
        rows.splice(0, rows.length, ...parsed);
        draw();
      }),
      button("Save manual table", async () => {
        const out = await run(() => api("POST", "/admin/tables", manualBody(division, date.value, rows)));
        if (!out) return;
        say("Manual table saved.");
        await show();
      }, { className: "fx-primary" }),
      confirmButton("Use computed table", "Click again to use computed", "This deletes the typed-in rows.", async () => {
        const out = await run(() => api("POST", "/admin/tables", manualBody(division, "", [])));
        if (!out) return;
        say("The table is worked out from the results again.");
        await show();
      }));
    box.append(el("div", { className: "fx-row" }, labelled("Last updated", date)), grid, paste, actions);
    return box;
  }

  return load();
}

if (typeof globalThis !== "undefined") globalThis.FX_TABS = Object.assign(globalThis.FX_TABS || {}, { tables: mountTables });

if (typeof module !== "undefined") {
  module.exports = { parsePasted, manualBody, gdLabel };
}
