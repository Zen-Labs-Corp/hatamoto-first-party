// Fixtures tab: the list of matches, add and edit, the round robin generator,
// CSV import and the progress of the writes. app.js mounts it with the shared
// helpers. Text is set with textContent or value, never as markup.
const FX_POLL_MS = 20000; // each poll writes up to 15 entries: 45 a minute, under the host limit of 60
const FX_RETRY_MS = 5000; // first wait after a failed poll; doubles up to FX_RETRY_MAX_MS
const FX_RETRY_MAX_MS = 60000;
const FX_BATCH_SIZE = 45; // matches written per minute

// ---- Pure helpers (also run by node)

// batchMinutes is how long m matches take to write, rounded up.
function batchMinutes(m) { return Math.ceil(m / FX_BATCH_SIZE); }

// progressText is the line under a progress bar.
function progressText(job) {
  const base = `${job.done} of ${job.total} written`;
  const failed = job.failed ? `, ${job.failed} failed` : "";
  return job.status === "done" ? `${base}${failed}. Finished.` : `${base}${failed}`;
}

// retryDelay is the wait before poll attempt n+1 after n failures in a row.
function retryDelay(failures) { return Math.min(FX_RETRY_MS * 2 ** Math.max(0, failures - 1), FX_RETRY_MAX_MS); }

// runningJobID is the first job the status reply says is still running, else 0.
function runningJobID(status) {
  const job = ((status && status.running_jobs) || [])[0];
  return job ? job.id : 0;
}

// pollJob polls a job until it stops running or the panel is gone. A failed
// poll (server restarting, network) does not end it: it shows "reconnecting"
// and tries again with a growing wait. io: get() -> job (throws on failure),
// show(job), reconnecting(failures), alive(), sleep(ms). Resolves with the
// last job seen when it is no longer running, else undefined.
async function pollJob(io, firstWaitMs = FX_POLL_MS) {
  let failures = 0;
  let wait = firstWaitMs;
  for (;;) {
    await io.sleep(wait);
    if (!io.alive()) return undefined;
    let job;
    try { job = await io.get(); } catch (e) {
      failures++;
      io.reconnecting(failures);
      wait = retryDelay(failures);
      continue;
    }
    if (!io.alive()) return undefined;
    failures = 0;
    wait = FX_POLL_MS;
    io.show(job);
    if (job.status !== "running") return job;
  }
}

// fixtureLine is "Home v Away".
function fixtureLine(row) { return `${row.home.name} v ${row.away.name}`; }

// whileBusy wraps a click handler: a click while the previous one is still
// running is ignored, and the button stays disabled until it settles.
function whileBusy(btn, fn) {
  let busy = false;
  return async (...args) => {
    if (busy) return undefined;
    busy = true;
    const was = btn.disabled;
    btn.disabled = true;
    try { return await fn(...args); } finally { busy = false; btn.disabled = was; }
  };
}

// previewSummary counts the rounds, matches and byes of a generate preview.
function previewSummary(preview) {
  const rounds = preview.rounds || [];
  const byes = rounds.filter((r) => r.bye).length;
  const minutes = batchMinutes(preview.matches);
  return {
    rounds: rounds.length, matches: preview.matches, byes,
    text: `${preview.matches} matches. Each becomes a match page, created in batches over about ${minutes} ${minutes === 1 ? "minute" : "minutes"}.`,
  };
}

// ---- The tab

function mountFixtures(panel, fx) {
  const { api, el, say, run, button, confirmButton, labelled, th, p, select, state } = fx;
  const f = { slot: null, competitions: [], sides: [], venues: [], rows: [], next: null, comp: 0, div: 0, tz: "UTC" };
  const body = el("div");
  panel.append(body);

  const divisions = () => (f.competitions.find((c) => c.id === f.comp) || { divisions: [] }).divisions;
  const divisionSides = () => f.sides.filter((s) => s.division_id === f.div);

  async function load() {
    const season = state.season;
    const [comps, sides] = await Promise.all([
      run(() => api("GET", "/admin/competitions", null, { season })),
      run(() => api("GET", "/admin/sides", null, { season })),
    ]);
    if (!comps || !sides) return;
    f.competitions = comps.competitions || [];
    f.sides = sides.sides || [];
    f.venues = sides.venues || [];
    if (!f.competitions.some((c) => c.id === f.comp)) f.comp = (f.competitions[0] || { id: 0 }).id;
    if (!divisions().some((d) => d.id === f.div)) f.div = (divisions()[0] || { id: 0 }).id;
    await loadRows(1);
    await resumeJobs();
  }

  async function loadRows(page) {
    const query = { season: state.season, page };
    if (f.comp) query.competition = f.comp;
    if (f.div) query.division = f.div;
    const data = await run(() => api("GET", "/admin/matches", null, query));
    if (!data) return;
    f.tz = data.timezone || "UTC";
    f.rows = page === 1 ? data.matches : f.rows.concat(data.matches);
    f.next = data.next_page;
    render();
  }

  function filters() {
    const comp = select([[0, "All competitions"], ...f.competitions.map((c) => [c.id, c.name])], f.comp);
    const div = select([[0, "All divisions"], ...divisions().map((d) => [d.id, d.name])], f.div);
    comp.addEventListener("change", async () => {
      f.comp = Number(comp.value);
      f.div = (divisions()[0] || { id: 0 }).id;
      await loadRows(1);
    });
    div.addEventListener("change", async () => { f.div = Number(div.value); await loadRows(1); });
    return el("div", { className: "fx-row" }, labelled("Competition", comp), labelled("Division", div));
  }

  function headline() {
    const comp = f.competitions.find((c) => c.id === f.comp);
    const div = divisions().find((d) => d.id === f.div);
    const parts = [comp ? comp.name : "All competitions", div ? div.name : "All divisions"];
    if (div) parts.push(`${divisionSides().length} sides`);
    return el("div", { className: "fx-headline", textContent: parts.join(" · ") });
  }

  function render() {
    body.replaceChildren(filters(), headline());
    const tools = el("div", { className: "fx-row" });
    const slot = el("div");
    f.slot = slot;
    tools.append(
      button("Import CSV", () => openImport(slot)),
      button("Generate round robin", () => openGenerate(slot)),
      button("Add fixture", () => openForm(slot, null)));
    body.append(tools, slot, table());
    if (f.next) body.append(button("Load more", () => loadRows(f.next)));
  }

  function table() {
    const tbody = el("tbody");
    for (const r of f.rows) {
      const status = [fx.stateLabel(r.state, r.state_reason), fx.syncLabel(r.sync, r.sync_error)].filter(Boolean).join(" · ");
      const tr = el("tr", { className: "fx-clickable" },
        el("td", { textContent: fx.dateLabel(r.kickoff, f.tz) }), el("td", { textContent: fixtureLine(r) }),
        el("td", { textContent: status }), el("td"));
      tr.addEventListener("click", () => openForm(f.slot, r));
      tbody.append(tr);
    }
    if (!f.rows.length) tbody.append(el("tr", {}, el("td", { colSpan: 4, className: "fx-muted", textContent: "No fixtures yet." })));
    return el("div", { className: "fx-scroll" },
      el("table", {}, el("thead", {}, el("tr", {}, th("Date"), th("Fixture"), th("Status"), th("Score"))), tbody));
  }

  // ---- Add and edit

  function openForm(slot, row) {
    slot.replaceChildren();
    const sideOpts = f.sides.map((s) => [s.id, s.name]);
    const compOpts = [[0, "None"], ...f.competitions.map((c) => [c.id, c.name])];
    const kick = row ? row.kickoff : "";
    const date = el("input", { type: "date", value: kick.slice(0, 10) });
    const time = el("input", { type: "time", value: kick ? kick.slice(11, 16) : "14:00" });
    const home = select(sideOpts, row ? row.home.id : (sideOpts[0] || [""])[0]);
    const away = select(sideOpts, row ? row.away.id : (sideOpts[1] || sideOpts[0] || [""])[0]);
    const comp = select(compOpts, row ? row.competition_id || 0 : f.comp);
    const div = select([[0, "None"]], 0);
    const fillDivisions = () => {
      const c = f.competitions.find((x) => x.id === Number(comp.value));
      div.replaceChildren(el("option", { value: "0", textContent: "None" }));
      for (const d of c ? c.divisions : []) div.append(el("option", { value: String(d.id), textContent: d.name }));
      div.value = "0";
    };
    fillDivisions();
    div.value = String(row ? row.division_id || 0 : f.div);
    if (div.value !== String(row ? row.division_id || 0 : f.div)) div.value = "0";
    comp.addEventListener("change", fillDivisions);
    const round = el("input", { type: "number", min: 0, max: 999, value: row && row.round ? row.round : "" });
    const venue = select([["", "No venue entry"], ...f.venues.map((v) => [v.id, v.name])], row ? row.venue_id || "" : "");
    const venueText = el("input", { type: "text", maxLength: 200, value: row ? row.venue_text || "" : "" });
    const st = select([["scheduled", "scheduled"], ["postponed", "postponed"]], row ? row.state : "scheduled");
    const reason = el("input", { type: "text", maxLength: 200, className: "fx-wide", value: row ? row.state_reason || "" : "" });
    const fields = el("div", { className: "fx-fields" });
    for (const [label, control] of [["Date", date], ["Time", time], ["Home", home], ["Away", away], ["Competition", comp], ["Division", div],
      ["Round", round], ["Venue entry", venue], ["Venue text", venueText], ["State", st], ["Reason", reason]]) {
      fields.append(el("span", { textContent: label }), control);
    }
    const actions = el("div", { className: "fx-row" });
    actions.append(button("Save", async () => {
      const out = await run(() => api("POST", "/admin/matches", {
        id: row ? row.id : 0, season_id: state.season, competition_id: Number(comp.value), division_id: Number(div.value),
        round: Number(round.value) || 0, home_side_id: Number(home.value), away_side_id: Number(away.value),
        date: date.value, time: time.value, venue_id: venue.value, venue_text: venueText.value,
        state: st.value, state_reason: reason.value,
      }));
      if (!out) return;
      say("Fixture saved.");
      await loadRows(1);
    }, { className: "fx-primary" }), button("Cancel", () => slot.replaceChildren()));
    if (row && fx.isOwner()) {
      actions.append(confirmButton("Delete", "Click again to delete", "This cannot be undone.", async () => {
        const out = await run(() => api("POST", `/admin/matches/${row.id}/delete`, {}));
        if (!out) return;
        say("Fixture deleted.");
        await loadRows(1);
      }));
    }
    slot.append(el("div", { className: "fx-box" }, fields, actions));
  }

  // ---- Progress

  // watchJob shows the progress of a job and polls it while it runs and the
  // panel is on screen. A resumed job (total unknown) is polled at once.
  function watchJob(slot, jobId, total) {
    const bar = el("progress", { className: "fx-progress", max: total || 1, value: 0 });
    const text = el("p", { textContent: progressText({ done: 0, total: total || 0, failed: 0, status: "running" }) });
    slot.replaceChildren(el("div", { className: "fx-box" }, bar, text));
    pollJob({
      get: () => api("GET", `/admin/jobs/${jobId}`),
      show: (job) => {
        bar.max = job.total || 1;
        bar.value = job.done + job.failed;
        text.textContent = progressText(job);
      },
      reconnecting: (n) => { text.textContent = `Reconnecting (attempt ${n})... writing resumes when the site is back.`; },
      alive: () => slot.isConnected,
      sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
    }, total ? FX_POLL_MS : 0).then((job) => (job ? loadRows(1) : undefined));
  }

  // resumeJobs picks up jobs still running (after a restart or a reload).
  async function resumeJobs() {
    let st;
    try { st = await api("GET", "/admin/status"); } catch (e) { return; }
    const id = runningJobID(st);
    if (id && f.slot && f.slot.isConnected) watchJob(f.slot, id, 0);
  }

  // ---- Generate

  function openGenerate(slot) {
    slot.replaceChildren();
    if (!f.comp || !f.div) { say("Pick a competition and a division first.", true); return; }
    const format = { double: el("input", { type: "radio", name: "fx-format", value: "double", checked: true }), single: el("input", { type: "radio", name: "fx-format", value: "single" }) };
    const first = el("input", { type: "date" });
    const time = el("input", { type: "time", value: "14:00" });
    const every = el("input", { type: "number", min: 1, max: 60, value: 7 });
    const venue = select([["", "none"], ...f.venues.map((v) => [v.id, v.name])], "");
    const out = el("div");
    const summary = el("p");
    const request = () => ({
      season_id: state.season, competition_id: f.comp, division_id: f.div,
      format: format.single.checked ? "single" : "double", first_date: first.value, time: time.value,
      every_days: Number(every.value) || 0, venue_id: venue.value,
    });
    const create = button("Create", null, { className: "fx-primary", disabled: true });
    create.addEventListener("click", whileBusy(create, async () => {
      const res = await run(() => api("POST", "/admin/generate", request()));
      if (res) watchJob(slot, res.job_id, res.matches);
    }));
    const preview = button("Preview fixtures", async () => {
      const res = await run(() => api("POST", "/admin/generate/preview", request()));
      if (!res) return;
      const sum = previewSummary(res);
      out.replaceChildren();
      for (const r of res.rounds) {
        out.append(el("h2", { textContent: `Round ${r.round} · ${r.date}` }));
        for (const m of r.matches) out.append(p(`${m.home} v ${m.away}${m.venue ? ` · ${m.venue}` : ""}`));
        if (r.bye) out.append(p(`${r.bye} has a bye`, "fx-muted"));
      }
      summary.textContent = sum.text;
      if (res.has_matches) out.append(p("This division already has matches.", "fx-errors"));
      create.disabled = Boolean(res.has_matches);
    });
    const fields = el("div", { className: "fx-fields" },
      el("span", { textContent: "Sides" }), el("span", { textContent: `${divisionSides().length} in ${(divisions().find((d) => d.id === f.div) || {}).name || ""}` }),
      el("span", { textContent: "Format" }), el("span", {}, el("label", {}, format.double, " Home and away"), " ", el("label", {}, format.single, " Single")),
      el("span", { textContent: "First round" }), el("span", {}, first, " ", time, " Every ", every, " days"),
      el("span", { textContent: "Venue" }), el("span", {}, "home side's venue, else ", venue));
    slot.append(el("div", { className: "fx-box" }, el("h2", { textContent: "Generate round robin" }), fields, summary,
      el("div", { className: "fx-row" }, preview, create, button("Cancel", () => slot.replaceChildren())), out));
  }

  // ---- Import

  function openImport(slot) {
    slot.replaceChildren();
    const kind = select([["fixtures", "Fixtures"], ["sides", "Sides"]], "fixtures");
    const comp = select([[0, "None"], ...f.competitions.map((c) => [c.id, c.name])], f.comp);
    const text = el("textarea", { className: "fx-wide", rows: 8 });
    const file = el("input", { type: "file", accept: ".csv,text/csv,text/plain" });
    file.addEventListener("change", () => {
      const reader = new FileReader();
      reader.onload = () => { text.value = String(reader.result || ""); };
      if (file.files[0]) reader.readAsText(file.files[0]);
    });
    const out = el("div");
    const request = () => ({ kind: kind.value, season_id: state.season, competition_id: Number(comp.value), csv: text.value });
    const commit = button("Import valid rows", null, { className: "fx-primary", disabled: true });
    commit.addEventListener("click", whileBusy(commit, async () => {
      const res = await run(() => api("POST", "/admin/import/commit", request()));
      if (!res) return;
      showErrors(out, res.errors);
      say(`${res.created} imported, ${res.skipped || 0} skipped.`);
      if (kind.value === "fixtures" && res.job_id) watchJob(slot, res.job_id, res.created);
      else await load();
    }));
    const check = button("Check", async () => {
      const res = await run(() => api("POST", "/admin/import/dry-run", request()));
      if (!res) return;
      showErrors(out, res.errors);
      out.append(p(`${res.rows} rows, ${res.valid} valid, ${res.skipped} already there.`));
      commit.disabled = res.valid - res.skipped <= 0;
    });
    slot.append(el("div", { className: "fx-box" }, el("h2", { textContent: "Import CSV" }),
      el("div", { className: "fx-row" }, labelled("Kind", kind), labelled("Competition", comp), file), text, out,
      el("div", { className: "fx-row" }, check, commit, button("Cancel", () => slot.replaceChildren()))));
  }

  function showErrors(out, errors) {
    out.replaceChildren();
    if (!errors || !errors.length) return;
    const list = el("ul", { className: "fx-errors" });
    for (const e of errors) list.append(el("li", { textContent: `Line ${e.line}: ${e.errors.join("; ")}` }));
    out.append(list);
  }

  return load();
}

if (typeof globalThis !== "undefined") globalThis.FX_TABS = Object.assign(globalThis.FX_TABS || {}, { fixtures: mountFixtures });

if (typeof module !== "undefined") {
  module.exports = { runningJobID, pollJob, retryDelay, whileBusy, batchMinutes, progressText, fixtureLine, previewSummary };
}
