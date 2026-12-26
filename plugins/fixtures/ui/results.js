// Results to add tab: matches that have kicked off without a result, and
// postponed ones. The office enters or corrects a result here, sets a match
// state, or sends the result link again. app.js mounts it with the shared
// helpers. Text is set with textContent or value, never as markup. The API
// never sends manager emails, only whether a side has one.

const FX_STATES = [["played", "Played"], ["postponed", "Postponed"], ["cancelled", "Cancelled"], ["abandoned", "Abandoned"], ["scheduled", "Rearranged"]];

// ---- Pure helpers (also run by node)

// rowLabel is the text of one row in the list.
function rowLabel(row, tz, dateLabel) {
  const when = dateLabel ? dateLabel(row.kickoff, tz) : row.kickoff;
  const match = `${row.home} v ${row.away}`;
  let status = "awaiting score";
  if (row.state === "postponed") status = row.state_reason ? `postponed · ${row.state_reason}` : "postponed";
  const note = row.off_reason ? `reported not played: ${row.off_reason}` : "";
  return { when, match, status, note };
}

// canResend: a link can go out when a side has a manager email and the match
// still has no result.
function canResend(row) {
  return row.state === "scheduled" && Boolean(row.home_email || row.away_email);
}

// intOrNull reads a number input: empty or not a whole number is null.
function intOrNull(text) {
  const t = String(text ?? "").trim();
  return /^-?\d+$/.test(t) ? Number(t) : null;
}

// kickoffISO turns a datetime-local value into an ISO time, "" when empty or invalid.
function kickoffISO(value) {
  if (!value) return "";
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "" : d.toISOString();
}

// resultBody is the POST body for the entered values. A played body holds a
// numeric score or a text score with who won, never both; the other states
// hold a reason and a kick-off.
function resultBody(v) {
  const state = v.state || "played";
  if (state !== "played") {
    return { state, reason: v.reason || "", kickoff: kickoffISO(v.kickoff) };
  }
  const home = intOrNull(v.home);
  const away = intOrNull(v.away);
  const numeric = home !== null || away !== null;
  const body = {
    state, home_score: numeric ? home : null, away_score: numeric ? away : null,
    score_text: numeric ? "" : (v.text || "").trim(), outcome: numeric ? "" : (v.outcome || ""),
    forfeit: v.forfeit || "", home_bonus: intOrNull(v.homeBonus) || 0, away_bonus: intOrNull(v.awayBonus) || 0,
    report_line: v.report || "",
  };
  return body;
}

// ---- The tab

function mountResults(panel, fx) {
  const { api, el, say, run, button, labelled, th, select, state, dateLabel } = fx;
  const body = el("div");
  panel.append(body);
  const tab = document.querySelector("#tab-results");

  async function load() {
    const data = await run(() => api("GET", "/admin/results", null, { season: state.season }));
    if (!data) return;
    if (tab) tab.textContent = `Results to add (${data.count || 0})`;
    render(data);
  }

  function render(data) {
    body.replaceChildren();
    const rows = data.rows || [];
    if (!rows.length) { body.append(fx.p("Nothing is waiting for a result.", "fx-muted")); return; }
    for (const row of rows) body.append(rowBox(row, data.timezone));
  }

  function rowBox(row, tz) {
    const label = rowLabel(row, tz, dateLabel);
    const slot = el("div");
    const line = el("div", { className: "fx-row fx-results" },
      el("span", { textContent: label.when }), el("strong", { textContent: label.match }), el("span", { textContent: label.status }));
    if (label.note) line.append(el("span", { className: "fx-muted", textContent: label.note }));
    line.append(button("Enter", () => openForm(slot, row)));
    const resend = button("Resend link", async () => {
      const out = await run(() => api("POST", `/admin/matches/${row.id}/resend`, {}));
      if (out) say("Queued. It goes out within 5 minutes.");
    }, { disabled: !canResend(row) });
    if (!canResend(row)) resend.title = "No manager email";
    line.append(resend);
    return el("div", {}, line, slot);
  }

  function openForm(slot, row) {
    const num = (max) => el("input", { type: "number", min: 0, max, step: 1 });
    const home = num(999), away = num(999), homeBonus = num(99), awayBonus = num(99);
    const text = el("input", { type: "text", maxLength: 40 });
    const outcome = select([["", "Who won?"], ["home", row.home], ["draw", "Draw"], ["away", row.away]], "");
    const forfeit = select([["", "No forfeit"], ["home", `${row.home} forfeits`], ["away", `${row.away} forfeits`]], "");
    const report = el("input", { type: "text", maxLength: 120 });
    const st = select(FX_STATES, "played");
    const reason = el("input", { type: "text", maxLength: 200 });
    const kickoff = el("input", { type: "datetime-local" });
    const fields = el("div", { className: "fx-fields" });
    const add = (labelText, control) => fields.append(el("span", { textContent: labelText }), control);
    add("Home score", home); add("Away score", away); add("Or score text", text); add("Who won (text score)", outcome);
    add("Forfeit", forfeit);
    if (row.bonus) { add("Home bonus", homeBonus); add("Away bonus", awayBonus); }
    add("Line for the website", report); add("What happened", st); add("Reason", reason); add("New kick-off", kickoff);
    const actions = el("div", { className: "fx-row" });
    actions.append(button("Save", async () => {
      const out = await run(() => api("POST", `/admin/matches/${row.id}/result`, resultBody({
        state: st.value, home: home.value, away: away.value, text: text.value, outcome: outcome.value, forfeit: forfeit.value,
        homeBonus: homeBonus.value, awayBonus: awayBonus.value, report: report.value, reason: reason.value, kickoff: kickoff.value,
      })));
      if (!out) return;
      say("Saved.");
      await load();
    }, { className: "fx-primary" }), button("Cancel", () => slot.replaceChildren()));
    slot.replaceChildren(el("div", { className: "fx-box" }, fields, actions));
    home.focus();
  }

  return load();
}

if (typeof globalThis !== "undefined") globalThis.FX_TABS = Object.assign(globalThis.FX_TABS || {}, { results: mountResults });

if (typeof module !== "undefined") {
  module.exports = { rowLabel, resultBody, canResend, intOrNull, kickoffISO };
}
