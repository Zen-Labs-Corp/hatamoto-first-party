// Shop admin page, Products tab: the Import panel. The page reads the CSV of a
// Shopify or WooCommerce export, keeps the columns the shop maps, groups the
// rows per product and sends whole groups in parts to POST /admin/products/import.
// All column mapping and checking is Go; the page only tokenises, groups and
// packs. Text from the file is set with textContent or value, never as markup.
const ProductImport = (() => {
  const ROUTE = "/admin/products/import";
  const MAX_ROWS = 2000;
  const MAX_PART_BYTES = 880 * 1024; // the route takes 900 KiB
  const RETRY_SECONDS = [1, 2, 4, 8, 16];

  const STR = {
    title: "Import products from a CSV",
    source: "Source",
    shopify: "Shopify",
    woo: "WooCommerce",
    pick: "CSV file",
    pasteLabel: "Or paste the CSV text here",
    pasteHelp: "If your browser does not open the file picker here, paste the text of the file instead.",
    pasteUse: "Use pasted text",
    check: "Check file",
    showList: "Show list",
    hideList: "Hide list",
    start: "Start import",
    create: "Create product pages",
    hint: "Core asks you to confirm, then you review and publish the changes under Changes. Variants and stock follow once the product pages exist. Images are not imported: add them to each product afterwards.",
    tooMany: "Split the file: at most 2000 rows per import.",
    noHeader: "The file is empty.",
    empty: "The file has no rows.",
    tooBig: "A product in this file is too large to send. Split the file.",
    noRuns: "This Hatamoto cannot start runs from the page.",
    started: "Started: watch it under Plugins, Shop, Runs, then publish its changes.",
  };

  const SHOPIFY_COLS = ["Handle", "Title", "Body (HTML)", "Option1 Name", "Option1 Value", "Option2 Name", "Option2 Value", "Option3 Name", "Option3 Value",
    "Variant SKU", "Variant Price", "Variant Compare At Price", "Variant Grams", "Variant Inventory Tracker", "Variant Inventory Qty", "Cost per item", "Status", "Image Src"];
  const WOO_COLS = ["ID", "Type", "SKU", "Name", "Parent", "Description", "Short description", "Regular price", "Sale price", "Manage stock?", "Stock", "Weight (kg)", "Weight", "Images"];
  for (let n = 1; n <= 6; n++) WOO_COLS.push(`Attribute ${n} name`, `Attribute ${n} value(s)`);
  const COLS = { shopify: SHOPIFY_COLS, woocommerce: WOO_COLS };
  const REQUIRED = { shopify: ["Handle"], woocommerce: ["Type", "Name"] };

  // ---- Pure helpers (also run by node)

  // parseCSV reads CSV text: BOM stripped, CRLF or LF, quoted fields with "" and
  // embedded newlines. Blank lines are dropped. lines[i] is the 1-based line the
  // record i (the first is the header) starts on, as the server reports it.
  function parseCSV(text) {
    let s = String(text || "");
    if (s.charCodeAt(0) === 0xfeff) s = s.slice(1);
    const records = [];
    const lines = [];
    let row = [];
    let cell = "";
    let quoted = false;
    let line = 1;
    let start = 1;
    const end = () => {
      row.push(cell);
      if (!(row.length === 1 && row[0] === "")) { records.push(row); lines.push(start); }
      row = []; cell = "";
    };
    for (let i = 0; i < s.length; i++) {
      const c = s[i];
      if (quoted) {
        if (c === '"') {
          if (s[i + 1] === '"') { cell += '"'; i++; } else quoted = false;
        } else {
          if (c === "\r" && s[i + 1] === "\n") i++;
          if (c === "\n" || c === "\r") line++;
          cell += c === "\r" ? "\n" : c;
        }
      } else if (c === '"' && cell === "") {
        quoted = true;
      } else if (c === ",") {
        row.push(cell); cell = "";
      } else if (c === "\n" || c === "\r") {
        if (c === "\r" && s[i + 1] === "\n") i++;
        end();
        line++;
        start = line;
      } else {
        cell += c;
      }
    }
    if (cell !== "" || row.length) end();
    return { header: records.length ? records[0] : [], rows: records.slice(1), lines: lines.slice(1) };
  }

  const norm = (h) => String(h).replace(/^\ufeff/, "").trim().toLowerCase();

  // keepColumns drops the columns the import does not read. Returns the kept
  // header and rows, and the required columns the file lacks.
  function keepColumns(source, header, rows) {
    const want = new Map(COLS[source].map((c) => [norm(c), c]));
    const idx = [];
    const kept = [];
    header.forEach((h, i) => {
      const name = want.get(norm(h));
      if (name && !kept.includes(name)) { idx.push(i); kept.push(name); }
    });
    const missing = REQUIRED[source].filter((c) => !kept.includes(c));
    return { header: kept, rows: rows.map((r) => idx.map((i) => r[i] === undefined ? "" : r[i])), missing };
  }

  // groupRows gathers whole products: [{rows, lines}]. Shopify groups by Handle
  // (rows without a handle continue the one before). WooCommerce keeps a variable
  // product with its variations, which name the parent as "id:<ID>" or by SKU and
  // may come before it.
  function groupRows(source, header, rows, lines) {
    const col = (name) => header.indexOf(name);
    const cellOf = (r, name) => { const i = col(name); return i < 0 ? "" : String(r[i] || "").trim(); };
    const groups = [];
    if (source === "shopify") {
      const byHandle = new Map();
      rows.forEach((r, i) => {
        const h = cellOf(r, "Handle");
        let g = h ? byHandle.get(h) : groups[groups.length - 1];
        if (!g) { g = { rows: [], lines: [] }; groups.push(g); if (h) byHandle.set(h, g); }
        g.rows.push(r); g.lines.push(lines[i]);
      });
      return groups;
    }
    const typeOf = (r) => cellOf(r, "Type").toLowerCase().split(",").map((t) => t.trim()).find((t) => t === "simple" || t === "variable" || t === "variation") || "";
    const parents = new Map();
    rows.forEach((r, i) => {
      if (typeOf(r) === "variation") return;
      const g = { rows: [r], lines: [lines[i]] };
      groups.push(g);
      if (typeOf(r) === "variable") {
        if (cellOf(r, "ID")) parents.set(`id:${cellOf(r, "ID")}`, g);
        if (cellOf(r, "SKU")) parents.set(cellOf(r, "SKU"), g);
      }
    });
    rows.forEach((r, i) => {
      if (typeOf(r) !== "variation") return;
      const g = parents.get(cellOf(r, "Parent"));
      if (g) { g.rows.push(r); g.lines.push(lines[i]); } else groups.push({ rows: [r], lines: [lines[i]] });
    });
    return groups;
  }

  // utf8Length is the byte length of the JSON text of a value.
  function utf8Length(value) {
    const s = JSON.stringify(value);
    let n = 0;
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      if (c < 0x80) n += 1;
      else if (c < 0x800) n += 2;
      else if (c >= 0xd800 && c <= 0xdbff) { n += 4; i++; } else n += 3;
    }
    return n;
  }

  // packParts cuts the groups into request bodies of at most maxBytes encoded.
  // A group is never split; null when one group alone is too large.
  function packParts(meta, header, groups, maxBytes = MAX_PART_BYTES) {
    const base = { import: meta.import, part: 9999, parts: 9999, source: meta.source, header, rows: [], lines: [], total: meta.total };
    const room = maxBytes - utf8Length(base);
    const bins = [];
    let cur = { rows: [], lines: [] };
    let size = 0;
    for (const g of groups) {
      const n = utf8Length(g.rows) + utf8Length(g.lines) + 2;
      if (n > room) return null;
      if (cur.rows.length && size + n > room) { bins.push(cur); cur = { rows: [], lines: [] }; size = 0; }
      cur.rows.push(...g.rows); cur.lines.push(...g.lines);
      size += n;
    }
    if (cur.rows.length) bins.push(cur);
    return bins.map((b, i) => ({ ...base, part: i + 1, parts: bins.length, rows: b.rows, lines: b.lines }));
  }

  // newImportId is 32 hex characters from the browser's random source.
  function newImportId() {
    const b = new Uint8Array(16);
    if (typeof crypto !== "undefined" && crypto.getRandomValues) crypto.getRandomValues(b);
    else for (let i = 0; i < b.length; i++) b[i] = Math.floor(Math.random() * 256);
    return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  }

  // sumDry adds the replies of the dry-run parts.
  function sumDry(replies) {
    const out = { products: [], skipped: [], images: 0 };
    for (const r of replies) {
      out.products.push(...(r.products || []));
      out.skipped.push(...(r.skipped || []));
      out.images += r.images || 0;
    }
    out.variants = out.products.reduce((n, x) => n + x.variants, 0);
    out.exists = out.products.filter((x) => x.exists).length;
    return out;
  }

  // dryLines words the dry-run totals.
  function dryLines(sum) {
    let head = `Dry run: ${sum.products.length} products, ${sum.variants} variants`;
    if (sum.skipped.length) {
      const reasons = [...new Set(sum.skipped.map((s) => s.reason))];
      head += `, ${sum.skipped.length} skipped (${reasons.slice(0, 3).join(", ")}${reasons.length > 3 ? ", ..." : ""})`;
    }
    const out = [head];
    if (sum.images) out.push(`${sum.images} image links not imported`);
    if (sum.exists) out.push(`${sum.exists} products already exist: their variants and stock will be replaced`);
    return out;
  }

  // withRetry runs fn again after 1, 2, 4, 8 and 16 s while the server says 429
  // or 5xx (or the call failed without a status), then gives up with the error.
  async function withRetry(fn, sleep) {
    for (let i = 0; ; i++) {
      try {
        return await fn();
      } catch (e) {
        const retryable = e.status === undefined || e.status === 429 || e.status >= 500;
        if (!retryable || i >= RETRY_SECONDS.length) throw e;
        await sleep(RETRY_SECONDS[i] * 1000);
      }
    }
  }

  const helpers = { parseCSV, keepColumns, groupRows, packParts, sumDry, dryLines, withRetry, MAX_ROWS, MAX_PART_BYTES };

  // ---- The panel

  function mount(container) {
    const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
    const st = { parsed: null, name: "", parts: null, sum: null, listOpen: false };
    const slots = { head: el("div"), pick: el("div"), file: el("div"), result: el("div"), progress: el("div") };
    container.replaceChildren(el("h3", { textContent: STR.title }), ...Object.values(slots));
    const call = (method, body, query) => withRetry(() => api(method, ROUTE, body, query), sleep);

    const radios = ["shopify", "woocommerce"].map((v, i) => el("input", { type: "radio", name: "imp-source", value: v, checked: i === 0 }));
    const source = () => (radios.find((r) => r.checked) || radios[0]).value;
    slots.head.replaceChildren(el("div", { className: "row" }, `${STR.source}: `,
      el("label", {}, radios[0], ` ${STR.shopify} `), el("label", {}, radios[1], ` ${STR.woo}`)));

    const input = el("input", { type: "file", accept: ".csv,text/csv" });
    input.setAttribute("aria-label", STR.pick);
    input.addEventListener("change", async () => {
      const f = input.files && input.files[0];
      if (f) await run(async () => loadText(f.name, await f.text()));
    });
    const paste = el("textarea", { rows: 4, className: "wide", id: "imp-paste", placeholder: STR.pasteLabel });
    paste.setAttribute("aria-label", STR.pasteLabel);
    slots.pick.replaceChildren(el("div", { className: "row" }, el("label", {}, `${STR.pick} `, input)), p(STR.pasteHelp, "muted"), paste,
      el("div", { className: "row" }, button(STR.pasteUse, () => loadText("pasted.csv", paste.value))));

    function loadText(name, content) {
      say("");
      slots.result.replaceChildren();
      st.parts = null; st.sum = null;
      const parsed = parseCSV(content);
      if (!parsed.header.length) { say(STR.noHeader, true); return; }
      if (!parsed.rows.length) { say(STR.empty, true); return; }
      if (parsed.rows.length > MAX_ROWS) { say(STR.tooMany, true); st.parsed = null; slots.file.replaceChildren(); return; }
      st.parsed = parsed; st.name = name;
      slots.file.replaceChildren(el("div", { className: "row" }, `${name}: ${parsed.rows.length} rows   `, button(STR.check, () => run(check))));
    }

    async function check() {
      const src = source();
      const kept = keepColumns(src, st.parsed.header, st.parsed.rows);
      if (kept.missing.length) { say(`This does not look like a ${src === "shopify" ? STR.shopify : STR.woo} export: the column ${kept.missing[0]} is missing.`, true); return; }
      const groups = groupRows(src, kept.header, kept.rows, st.parsed.lines);
      const parts = packParts({ import: newImportId(), source: src, total: kept.rows.length }, kept.header, groups);
      if (!parts) { say(STR.tooBig, true); return; }
      st.parts = parts;
      const replies = [];
      for (const part of parts) replies.push(await call("POST", part, { dry: "1" }));
      st.sum = sumDry(replies);
      st.listOpen = false;
      drawResult();
    }

    function drawResult() {
      const sum = st.sum;
      const kids = dryLines(sum).map((t, i) => p(t, i ? "muted" : ""));
      const bar = el("div", { className: "row" });
      if (sum.products.length || sum.skipped.length) bar.append(button(st.listOpen ? STR.hideList : STR.showList, () => { st.listOpen = !st.listOpen; drawResult(); }));
      if (sum.products.length) bar.append(button(STR.start, () => run(commit)));
      kids.push(bar);
      if (st.listOpen) kids.push(list(sum));
      slots.result.replaceChildren(...kids);
    }

    function list(sum) {
      const body = el("tbody");
      for (const x of sum.products) {
        body.append(el("tr", {}, cell(x.name), cell(String(x.variants)), cell(String(x.stock)), cell(x.price), cell(x.exists ? "exists, will be replaced" : "new")));
      }
      const out = [];
      if (sum.products.length) out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, th("Product"), th("Variants"), th("Stock"), th("Price"), th("State"))), body)));
      if (sum.skipped.length) {
        const sk = el("tbody");
        for (const s of sum.skipped) sk.append(el("tr", {}, cell(String(s.line)), cell(s.ref || ""), cell(s.reason)));
        out.push(p("Skipped rows", "muted"), scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, th("Line"), th("Product"), th("Reason"))), sk)));
      }
      return el("div", {}, ...out);
    }

    async function commit() {
      for (const part of st.parts) await call("POST", part);
      say("Staged. Create the product pages below.");
      await showState();
    }

    // showState reads the newest import and shows its progress and the next batch.
    async function showState() {
      let s;
      try { s = await api("GET", ROUTE); } catch { slots.progress.replaceChildren(); return; }
      if (!s || s.state === "none") { slots.progress.replaceChildren(); return; }
      const kids = [p(`${s.applied} of ${s.total} products have their variants and stock.`)];
      if (s.state === "done") kids.push(p("This import is finished.", "muted"));
      if (s.next) {
        const inputs = s.next.inputs;
        kids.push(p(`Batch ${s.next.batch} of ${s.batches.length}`),
          button(STR.create, () => startRun(inputs)), p(STR.hint, "muted"));
      }
      slots.progress.replaceChildren(el("div", { className: "panel-box" }, ...kids));
    }

    // startRun is called straight from the click: core wants the click.
    function startRun(inputs) {
      if (typeof hatamoto.runInputs !== "function") { say(STR.noRuns, true); return undefined; }
      return Promise.resolve(hatamoto.runInputs("import_products", inputs)).then((r) => {
        if (r && r.ok === true) say(STR.started);
        else say(runError(r), true);
      }, (e) => say(e.message, true));
    }

    function runError(r) {
      const e = r && r.error;
      if (typeof e === "string" && e) return e;
      if (e && e.message) return e.message;
      return "The run could not be started.";
    }

    showState();
  }

  return { mount, helpers };
})();
