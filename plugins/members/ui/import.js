// Import tab (owner only): pick a member file, parse it here, send it in chunks,
// show the dry run and commit it. Loaded before app.js; it gets the page's
// helpers through mount(). The file is read and parsed in this page and only
// the mapped rows leave it, as JSON for the plugin route. Text is set with
// textContent or value, never as markup. The frame cannot save files, so the
// dry-run CSV is fetched into a read-only box.
(function (root) {
  const BASE = "/api/v1/p/members";
  const MAX_CHUNK_BYTES = 880 * 1024; // under the server's 900 KiB cap
  const MAX_CHUNK_ROWS = 5000;
  const MAX_FILE_ROWS = 100000;
  const CSV_PART_ROWS = 10000;
  const RETRY_SECONDS = [1, 2, 4, 8, 16];
  const PRESETS = [["platform-s", "Platform S"], ["platform-g", "Platform G"], ["generic", "Generic"]];
  const FIELDS = [["email", "email"], ["name", "name"], ["note", "note"], ["status", "status"],
    ["stripe_customer_id", "Stripe customer"], ["comp_until", "comp until"], ["labels", "labels"], ["tier", "tier"]];

  const STR = {
    dryRunCsv: "Dry-run CSV address",
    stripeOn: "Stripe is connected to the same account your old platform used. Paid subscribers keep their plans and renewal dates. Nobody is charged again.",
    stripeRefused: "Stripe refused the secret key. Check it in Settings; until it passes, paid rows are imported as free.",
    checkUnfinished: "Stripe check not finished",
    stripeOff: "Connect Stripe to match paid subscribers",
    stripeOffHelp: "Until then paid rows show as not checked and are imported as free.",
    file: "File", preset: "Preset", pick: "Choose a member file (.csv)",
    pasteHelp: "If the file picker does not open here, paste the file's text instead.",
    pasteLabel: "Pasted CSV", pasteUse: "Use pasted text",
    mapHelp: "Map columns (generic only): email is required.", none: "(none)",
    tooMany: "Split the file: at most 100,000 rows per import.",
    empty: "The file has no rows.", noHeader: "The file has no header line.",
    check: "Check file", retry: "Retry", cancel: "Cancel",
    checking: (x, y) => `Checking ... chunk ${x} of ${y}`,
    matching: (n) => `Matching paid members in Stripe: ${n} left`,
    matchingStart: "Matching paid members ...",
    waiting: (s) => `Waiting ${s} s, then trying again ...`,
    stopped: "Stopped. Nothing was imported. Press Retry: a repeat changes nothing.",
    dryTitle: (file) => `${file} - dry run, nothing written yet`,
    csvBtn: "Download dry-run CSV", csvHint: "The frame cannot save files. Copy the text below, or select the address and open it in a new tab.",
    csvText: "Dry-run CSV text", csvLoading: "Loading the dry-run CSV ...", csvAddress: "Address of the first part",
    importBtn: (n) => `Import ${fmt(n)} members`, importArmed: "Click again to import", importHint: "This writes the members. A repeat changes nothing.",
    importing: (n, k) => `Importing ${fmt(n)} members ... step ${k} (never leave this page)`,
    safe: "Safe to retry: a repeat changes nothing.",
    done: (r) => `Imported ${fmt(r.imported || 0)} members, ${fmt(r.merged || 0)} merged, ${fmt(r.suppressed || 0)} on the suppression list, ${fmt(r.invalid || 0)} skipped.`,
    stopFee: "Then ask your old platform to stop its fee on the moved subscriptions; the README has the steps.",
    runs: "Earlier imports", noRuns: "No imports yet.", file2: "File", state: "State", rows: "Rows", when: "Date",
  };

  const LINES = {
    free: "Free members", found: "Paid, found in Stripe", missing: "Paid, not found in Stripe", unchecked: "Paid, not checked",
    comp: "Complimentary", compFree: "Complimentary without a tier or end date", plans: "Existing members, paid plan added", unsub: "Unsubscribed or bounced", dup: "Duplicates", invalid: "Invalid addresses",
  };
  const NOTES = {
    missing: "imported as free, listed to check", unchecked: "Connect Stripe to match paid subscribers; imported as free",
    plans: "the rest of their record is kept", comp: "kept as comp", compFree: "imported as free", unsub: "to the suppression list", dup: "merged", invalid: "skipped",
  };

  function fmt(n) { return new Intl.NumberFormat("en").format(n); }

  // ---- Pure helpers (also run by node)

  // parseCSV reads CSV text: BOM stripped, CRLF or LF, quoted fields with ""
  // and embedded newlines. The first record is the header.
  function parseCSV(text) {
    let s = String(text || "");
    if (s.charCodeAt(0) === 0xfeff) s = s.slice(1);
    const records = [];
    let row = [];
    let cell = "";
    let quoted = false;
    for (let i = 0; i < s.length; i++) {
      const c = s[i];
      if (quoted) {
        if (c !== '"') cell += c;
        else if (s[i + 1] === '"') { cell += '"'; i++; } else quoted = false;
      } else if (c === '"' && cell === "") {
        quoted = true;
      } else if (c === ",") {
        row.push(cell); cell = "";
      } else if (c === "\n" || c === "\r") {
        if (c === "\r" && s[i + 1] === "\n") i++;
        row.push(cell); records.push(row); row = []; cell = "";
      } else {
        cell += c;
      }
    }
    if (cell !== "" || row.length) { row.push(cell); records.push(row); }
    return { header: records.length ? records[0] : [], rows: records.slice(1) };
  }

  function norm(h) { return String(h).replace(/^\ufeff/, "").trim().toLowerCase(); }

  // detectPreset names the preset whose columns the header has (as the server does).
  function detectPreset(header) {
    const has = new Set((header || []).map(norm));
    const all = (...names) => names.every((n) => has.has(n));
    if (all("email", "subscribed_to_emails", "complimentary_plan", "stripe_customer_id")) return "platform-g";
    if (all("email", "active_subscription", "email_disabled")) return "platform-s";
    return "generic";
  }

  const encoder = typeof TextEncoder !== "undefined" ? new TextEncoder() : null;
  function byteLength(value) { return encoder.encode(JSON.stringify(value)).length; }

  // chunkRows cuts the rows into request bodies, each at most MAX_CHUNK_BYTES
  // encoded and MAX_CHUNK_ROWS rows. meta = {run, file, preset, mapping}.
  // first_line is the record number: the header is line 1.
  function chunkRows(meta, header, rows) {
    const base = { run: meta.run, chunk: 0, chunks: 0, file: meta.file, preset: meta.preset, mapping: meta.mapping || {}, header, rows: [], first_line: 2 };
    const room = MAX_CHUNK_BYTES - byteLength({ ...base, chunks: 9999, first_line: 99999999 });
    const groups = [];
    let cur = [];
    let size = 0;
    for (const row of rows) {
      const n = byteLength(row) + 1;
      if (cur.length && (size + n > room || cur.length >= MAX_CHUNK_ROWS)) { groups.push(cur); cur = []; size = 0; }
      cur.push(row);
      size += n;
    }
    if (cur.length || !groups.length) groups.push(cur);
    let line = 2;
    return groups.map((g, i) => {
      const body = { ...base, chunk: i, chunks: groups.length, rows: g, first_line: line };
      line += g.length;
      return body;
    });
  }

  // runId is 32 hex characters from the browser's random source.
  function runId() {
    const b = new Uint8Array(16);
    (typeof crypto !== "undefined" ? crypto : globalThis.crypto).getRandomValues(b);
    return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  }

  function by(counts) { return (counts && counts.by_outcome) || {}; }

  // importTotal is the number of members the import will add.
  function importTotal(counts) {
    const o = by(counts);
    return ["free", "paid_found", "paid_missing", "paid_unchecked", "comp", "unsubscribed"].reduce((t, k) => t + (o[k] || 0), 0);
  }

  // dryRunLines are the rows of the dry-run block: [label, count, note].
  // tiers maps a tier slug to its name.
  function dryRunLines(counts, tiers) {
    const o = by(counts);
    const names = tiers || {};
    const per = Object.entries((counts && counts.paid_by_tier) || {}).sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1))
      .map(([slug, n]) => `${names[slug] || slug} ${fmt(n)}`).join(", ");
    const out = [
      [LINES.free, fmt(o.free || 0), ""],
      [LINES.found, fmt(o.paid_found || 0), per ? `(${per})` : ""],
    ];
    if (o.paid_missing) out.push([LINES.missing, fmt(o.paid_missing), NOTES.missing]);
    if (o.paid_unchecked) out.push([LINES.unchecked, fmt(o.paid_unchecked), NOTES.unchecked]);
    if (o.existing_paid_found) out.push([LINES.plans, fmt(o.existing_paid_found), NOTES.plans]);
    out.push([LINES.comp, fmt(o.comp || 0), NOTES.comp]);
    if (counts && counts.comp_as_free) out.push([LINES.compFree, fmt(counts.comp_as_free), NOTES.compFree]);
    const paidUnsub = (counts && counts.paid_suppressed) || 0;
    out.push([LINES.unsub, fmt((o.unsubscribed || 0) + paidUnsub), paidUnsub ? `${NOTES.unsub}, ${fmt(paidUnsub)} of them paid rows` : NOTES.unsub]);
    out.push([LINES.dup, fmt((o.duplicate || 0) + (o.existing || 0)), NOTES.dup]);
    if (o.invalid) out.push([LINES.invalid, fmt(o.invalid), NOTES.invalid]);
    return out;
  }

  // csvParts is how many parts of the dry-run CSV a file of n rows has.
  function csvParts(n) { return Math.max(1, Math.ceil(n / CSV_PART_ROWS)); }

  // joinParts puts the parts of the dry-run CSV together, the header once.
  function joinParts(parts) {
    return parts.map((p, i) => (i === 0 ? p : p.slice(p.indexOf("\n") + 1))).join("");
  }

  // guessMapping preselects, for each field, the header of the same name.
  function guessMapping(header) {
    const out = {};
    for (const [field] of FIELDS) {
      const h = (header || []).find((x) => norm(x) === field || norm(x).replace(/ /g, "_") === field);
      if (h !== undefined) out[field] = h;
    }
    return out;
  }

  // withRetry runs fn again after 1, 2, 4, 8 and 16 s while the server says 429
  // or 5xx (or the call failed without a status), then gives up with the error.
  async function withRetry(fn, sleep, onWait) {
    for (let i = 0; ; i++) {
      try {
        return await fn();
      } catch (e) {
        const retryable = e.status === undefined || e.status === 429 || e.status >= 500;
        if (!retryable || i >= RETRY_SECONDS.length) throw e;
        if (onWait) onWait(RETRY_SECONDS[i]);
        await sleep(RETRY_SECONDS[i] * 1000);
      }
    }
  }

  // stripeLine names the Stripe line to show: "off" without a key, "on" when the
  // live key check passed, "refused" when it failed or could not be run.
  function stripeLine(ready, check) {
    if (!ready) return "off";
    return check && check.ok === true ? "on" : "refused";
  }

  // runStateLabel words a run state for the runs table.
  function runStateLabel(state) {
    return state === "checking" ? STR.checkUnfinished : state;
  }

  const helpers = { stripeLine, runStateLabel, parseCSV, detectPreset, chunkRows, runId, dryRunLines, importTotal, csvParts, joinParts, guessMapping, withRetry, MAX_CHUNK_BYTES, PRESETS };

  function mount(panel, deps) {
    const { api, el, say, run, confirmButton, copyField } = deps;
    const tierNames = {};
    for (const t of deps.tiers || []) tierNames[t.slug] = t.name;
    const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
    const state = { file: "", header: [], rows: [], preset: "generic", mapping: {}, run: "", stripeReady: false, counts: null, busy: false, sent: 0 };

    const slots = { head: el("div"), pick: el("div"), options: el("div"), status: el("div"), result: el("div"), runs: el("div") };
    panel.replaceChildren(...Object.values(slots));

    const button = (text, onClick, props = {}) => {
      const b = el("button", { type: "button", textContent: text, ...props });
      b.addEventListener("click", onClick);
      return b;
    };
    const text = (t, className = "") => el("p", { textContent: t, className });

    function progress(message, value, max) {
      const bar = value === undefined ? el("progress") : el("progress", { max, value });
      slots.status.replaceChildren(text(message), bar);
    }

    // call posts to a route, retrying as withRetry says, and shows the wait.
    function call(path, body) {
      return withRetry(() => api("POST", path, body), sleep, (s) => slots.status.replaceChildren(text(STR.waiting(s), "muted")));
    }

    function loadText(name, content) {
      const parsed = parseCSV(content);
      say("");
      slots.result.replaceChildren();
      slots.status.replaceChildren();
      if (!parsed.header.length) { say(STR.noHeader, true); return; }
      if (!parsed.rows.length) { say(STR.empty, true); return; }
      if (parsed.rows.length > MAX_FILE_ROWS) { say(STR.tooMany, true); return; }
      Object.assign(state, { file: name, header: parsed.header, rows: parsed.rows, preset: detectPreset(parsed.header), mapping: guessMapping(parsed.header), run: "", sent: 0, counts: null });
      drawOptions();
    }

    function drawPicker() {
      const input = el("input", { type: "file", accept: ".csv,text/csv" });
      input.addEventListener("change", async () => {
        const f = input.files && input.files[0];
        if (f) await run(async () => loadText(f.name, await f.text()));
      });
      const paste = el("textarea", { rows: 4, className: "wide", id: "imp-paste", placeholder: STR.pasteLabel });
      slots.pick.replaceChildren(el("div", { className: "row" }, el("label", {}, `${STR.pick} `, input)),
        text(STR.pasteHelp, "muted"),
        el("label", { htmlFor: "imp-paste", className: "vh", textContent: STR.pasteLabel }), paste, el("div", { className: "row" }, button(STR.pasteUse, () => loadText("pasted.csv", paste.value))));
    }

    function drawOptions() {
      const preset = el("select", {}, ...PRESETS.map(([v, label]) => el("option", { value: v, textContent: label, selected: v === state.preset })));
      const out = [el("p", {}, `${STR.file}: ${state.file} (${fmt(state.rows.length)} rows)   `, el("label", {}, `${STR.preset}: `, preset))];
      const mapBox = el("div", { className: "fields" });
      const drawMap = () => {
        mapBox.replaceChildren();
        mapBox.hidden = state.preset !== "generic";
        if (mapBox.hidden) return;
        for (const [field, label] of FIELDS) {
          const sel = el("select", { id: `imp-map-${field}` }, el("option", { value: "", textContent: STR.none }),
            ...state.header.map((h) => el("option", { value: h, textContent: h, selected: state.mapping[field] === h })));
          sel.addEventListener("change", () => { if (sel.value) state.mapping[field] = sel.value; else delete state.mapping[field]; });
          mapBox.append(el("label", { htmlFor: sel.id }, label), sel);
        }
      };
      preset.addEventListener("change", () => { state.preset = preset.value; drawMap(); });
      drawMap();
      out.push(mapBox, el("div", { className: "row" }, button(STR.check, () => checkFile(false), { className: "primary" })));
      slots.options.replaceChildren(...out);
    }

    async function checkFile(reuse) {
      if (state.busy) return;
      if (state.preset === "generic" && !state.mapping.email) { say(STR.mapHelp, true); return; }
      state.busy = true;
      slots.result.replaceChildren();
      if (!reuse || !state.run) { state.run = runId(); state.sent = 0; }
      const meta = { run: state.run, file: state.file, preset: state.preset, mapping: state.preset === "generic" ? { ...state.mapping } : {} };
      try {
        const bodies = chunkRows(meta, state.header, state.rows);
        // A retry goes on where the run is: chunks the run already holds are not sent again
        // (a run that left staging refuses them), the dry run continues.
        for (const b of bodies.slice(state.sent)) {
          progress(STR.checking(b.chunk + 1, b.chunks), b.chunk, b.chunks);
          await call("/admin/import/chunk", b);
          state.sent = b.chunk + 1;
        }
        progress(STR.matchingStart);
        let data;
        do {
          data = await call("/admin/import/dry-run", { run: state.run });
          if (data.again) progress(STR.matching(data.left || 0));
        } while (data.again);
        state.counts = data.counts;
        slots.status.replaceChildren();
        drawDryRun();
      } catch (e) {
        slots.status.replaceChildren(text(STR.stopped, "muted"), button(STR.retry, () => checkFile(true)));
        say(e.message, true);
      } finally {
        state.busy = false;
      }
    }

    function drawDryRun() {
      const body = el("tbody");
      for (const cells of dryRunLines(state.counts, tierNames)) {
        body.append(el("tr", {}, ...cells.map((c, i) => el("td", { textContent: c, className: i === 1 ? "num" : "" }))));
      }
      const total = importTotal(state.counts);
      const csvBox = el("div");
      const act = el("div", { className: "row" },
        confirmButton(STR.importBtn(total), STR.importArmed, STR.importHint, () => commit(total)),
        button(STR.csvBtn, () => showCSV(csvBox)));
      slots.result.replaceChildren(el("h2", { textContent: STR.dryTitle(state.file) }),
        el("div", { className: "table-scroll" }, el("table", {}, body)), act, csvBox, text(STR.stopFee, "muted"));
    }

    // showCSV fetches the dry-run CSV part by part into a read-only box.
    async function showCSV(box) {
      box.replaceChildren(text(STR.csvLoading, "muted"));
      await run(async () => {
        const parts = [];
        for (let part = 1; part <= csvParts(state.rows.length); part++) {
          const res = await withRetry(async () => {
            const r = await hatamoto.route("GET", "/admin/import/dry-run.csv", null, { run: state.run, part: String(part) });
            if (r.status >= 400) { const err = new Error(`HTTP ${r.status}`); err.status = r.status; throw err; }
            return r;
          }, sleep);
          parts.push(res.body || "");
        }
        const area = el("textarea", { readOnly: true, rows: 10, className: "wide", id: "imp-csv", value: joinParts(parts) });
        area.addEventListener("click", () => area.select());
        box.replaceChildren(text(STR.csvHint, "muted"),
          el("label", { htmlFor: "imp-csv", className: "vh", textContent: STR.csvText }), area, text(STR.csvAddress, "muted"),
          copyField(`${BASE}/admin/import/dry-run.csv?run=${state.run}&part=1`, STR.dryRunCsv));
      });
    }

    async function commit(total) {
      if (state.busy) return;
      state.busy = true;
      try {
        let k = 0;
        let data;
        do {
          progress(`${STR.importing(total, ++k)} ${STR.safe}`);
          data = await call("/admin/import/commit", { run: state.run });
        } while (data.again);
        slots.status.replaceChildren();
        slots.result.replaceChildren(text(STR.done(data.counts || {})), text(STR.stopFee, "muted"));
        await drawRuns();
      } catch (e) {
        slots.status.replaceChildren(text(STR.safe, "muted"), button(STR.retry, () => commit(total)));
        say(e.message, true);
      } finally {
        state.busy = false;
      }
    }

    async function drawRuns() {
      const data = await run(() => api("GET", "/admin/import/runs"));
      if (!data) return;
      state.stripeReady = Boolean(data.stripe_ready);
      const check = state.stripeReady ? await api("POST", "/admin/stripe/test", {}).catch(() => null) : null;
      const line = stripeLine(state.stripeReady, check);
      if (line === "on") slots.head.replaceChildren(text(STR.stripeOn));
      else if (line === "refused") slots.head.replaceChildren(text(STR.stripeRefused), text(STR.stripeOffHelp, "muted"));
      else slots.head.replaceChildren(text(STR.stripeOff), text(STR.stripeOffHelp, "muted"));
      const runs = data.runs || [];
      if (!runs.length) { slots.runs.replaceChildren(el("h2", { textContent: STR.runs }), text(STR.noRuns, "muted")); return; }
      const head = el("tr", {}, ...[STR.file2, STR.state, STR.rows, STR.when].map((x) => el("th", { textContent: x })));
      const body = el("tbody");
      for (const r of runs) {
        body.append(el("tr", {}, ...[r.file, runStateLabel(r.state), fmt(r.rows || 0), String(r.created_at || "").slice(0, 10)].map((x) => el("td", { textContent: x }))));
      }
      slots.runs.replaceChildren(el("h2", { textContent: STR.runs }), el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
    }

    drawPicker();
    return drawRuns();
  }

  root.membersImport = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
