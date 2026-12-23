// Shop admin page, Products tab: the product list and, for one product, its
// options and the variant grid. The owner edits options, prices, the at-zero
// rule and archives rows; an editor sees the same grid and edits stock only.
// Text is set with textContent or value only. Every input and button in a row
// is named by its product and variant for screen readers.
const ProductsTab = (() => {
  const LIST_HEADS = ["Product", "Status", "Variants", "Options", ""];
  const HEADS_OWNER = ["Select", "Variant", "Kind", "Price", "Was", "SKU", "Tax class", "Stock", "At zero", "Actions"];
  const HEADS_EDITOR = ["Variant", "Kind", "Price", "Was", "SKU", "Stock", "At zero", "Actions"];
  const TAX_CLASSES = [["", "Standard"], ["reduced", "Reduced"], ["zero", "Zero"]];
  // a stored "standard" is the same class as none
  const taxOf = (v) => (v.tax_class === "standard" ? "" : v.tax_class || "");
  const taxText = (v) => (TAX_CLASSES.find(([k]) => k === taxOf(v)) || TAX_CLASSES[0])[1];
  const KINDS = [["physical", "Physical"], ["digital", "Digital"], ["gift_card", "Gift card"]];
  const kindOf = (v) => (v.kind === "digital" || v.kind === "gift_card" ? v.kind : "physical");
  const kindText = (v) => (KINDS.find(([k]) => k === kindOf(v)) || KINDS[0])[1];
  const MAX_FILES = 5; // files per variant; the server takes at most 5
  const CHUNK = 25; // rows per POST; the server takes at most 25
  const MAX_ON_HAND = 99999;

  const panel = () => $("#panel-products");
  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };
  let showArchived = false;
  let historyOpen = new Set();

  async function open() {
    const data = await run(() => api("GET", "/admin/products"));
    if (!data) return;
    const out = [el("h2", { textContent: "Products" })];
    const items = data.products || [];
    if (!items.length) out.push(p("No products yet. Add them in Content.", "muted"));
    else {
      const body = el("tbody");
      for (const it of items) {
        const openBtn = named(button("Open", () => openProduct(it.id)), `Open ${it.name}`);
        body.append(labelRow(LIST_HEADS, cell(it.name), cell(it.status), el("td", { className: "num", textContent: String(it.variants) }),
          cell((it.options || []).join(", ") || "-"), cell(openBtn)));
      }
      out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...LIST_HEADS.map((h) => th(h, h === "Variants" ? "num" : "")))), body)));
    }
    if (isOwner() && typeof ProductImport !== "undefined") {
      const box = el("div", { className: "panel-box import-panel" });
      out.push(box);
      panel().replaceChildren(...out);
      ProductImport.mount(box);
      return;
    }
    panel().replaceChildren(...out);
  }

  async function openProduct(id) {
    const data = await run(() => api("GET", `/admin/products/${encodeURIComponent(id)}`));
    if (!data) return;
    showArchived = false;
    historyOpen = new Set();
    render(data);
  }

  // reload shows the product again, keeping the archived toggle and the open histories.
  async function reload(id) {
    const data = await run(() => api("GET", `/admin/products/${encodeURIComponent(id)}`));
    if (data) render(data);
  }

  const stopText = (v) => (v.oversell === "continue" ? "Keep selling" : "Stop selling");

  function stockText(v) {
    if (!v.tracked) return "not tracked";
    return v.reserved > 0 ? `${v.on_hand ?? 0} (${v.reserved} held)` : String(v.on_hand ?? 0);
  }

  // optionsEditor is the owner's option editor; it works on a copy of the options.
  function optionsEditor(data) {
    const pr = data.product;
    const box = el("div", { className: "panel-box" });
    const was = data.options || [];
    const draft = was.map((o) => ({ name: o.name, values: [...o.values] }));
    const max = data.max_options || 3;
    const maxValues = data.max_values || 20;
    const msg = el("span", { className: "stock-warn" });

    const count = () => draft.reduce((n, o) => n * Math.max(o.values.length, 1), 1);

    async function save() {
      msg.textContent = "";
      try {
        await api("POST", `/admin/products/${encodeURIComponent(pr.id)}`, { options: draft, was });
      } catch (e) {
        if (e.status === 409) { say("The options changed elsewhere; showing the saved ones.", true); await reload(pr.id); return; }
        msg.textContent = e.message;
        return;
      }
      await reload(pr.id);
      say("Options saved.");
    }

    function draw() {
      const kids = [];
      draft.forEach((o, i) => {
        const chips = el("span", { className: "chips" });
        for (const v of o.values) {
          chips.append(el("span", { className: "chip" }, `${v} `,
            named(button("\u00d7", () => { o.values.splice(o.values.indexOf(v), 1); draw(); }), `Remove ${v} from ${o.name}: ${pr.name}`)));
        }
        const nameIn = named(el("input", { type: "text", value: o.name, maxLength: 40 }), `Option ${i + 1} name: ${pr.name}`);
        nameIn.addEventListener("input", () => { o.name = nameIn.value; });
        const addIn = named(el("input", { type: "text", maxLength: 40 }), `New value for ${o.name}: ${pr.name}`);
        const add = () => {
          const v = addIn.value.trim();
          if (!v) return;
          if (o.values.length >= maxValues) { msg.textContent = `At most ${maxValues} values per option.`; return; }
          if (o.values.some((x) => x.toLowerCase() === v.toLowerCase())) { msg.textContent = `${v} is already a value of ${o.name}.`; return; }
          o.values.push(v);
          draw();
        };
        kids.push(el("div", { className: "row" }, el("strong", { textContent: `Option ${i + 1}` }), nameIn, chips, addIn,
          named(button("+ value", add), `Add value to ${o.name}: ${pr.name}`),
          named(button("Remove option", () => { draft.splice(i, 1); draw(); }), `Remove option ${o.name}: ${pr.name}`)));
      });
      if (draft.length < max) {
        kids.push(named(button(`+ Add option ${draft.length + 1}`, () => { draft.push({ name: "", values: [] }); draw(); }), `Add option ${draft.length + 1}: ${pr.name}`));
      }
      const n = count();
      kids.push(p(n > data.cap ? `These options make ${n} variants; the limit is ${data.cap}.` : `These options make ${n} variants. Removing a value archives its variants.`, n > data.cap ? "stock-warn" : "muted"));
      kids.push(el("div", { className: "row" }, named(button("Save options", save, { className: "primary" }), `Save options: ${pr.name}`), msg));
      box.replaceChildren(...kids);
    }
    draw();
    return box;
  }

  // grid builds the table and remembers each row's controls.
  function grid(data, owner, shown) {
    const pr = data.product;
    const cur = state.status && state.status.currency;
    const rows = [];
    const heads = owner ? HEADS_OWNER : HEADS_EDITOR;
    const body = el("tbody");
    for (const v of shown) {
      const what = `${pr.name}, ${v.label}`;
      const r = { v, what };
      const cells = [];
      if (owner) {
        r.pick = named(el("input", { type: "checkbox" }), `Select: ${what}`);
        cells.push(cell(r.pick));
      }
      cells.push(cell(v.archived ? `${v.label} (archived)` : v.label));
      if (owner && !v.archived) {
        r.kind = named(select(KINDS, kindOf(v)), `Kind: ${what}`);
        cells.push(cell(r.kind));
      } else cells.push(cell(kindText(v)));
      if (owner && !v.archived) {
        r.price = named(el("input", { type: "text", className: "money", value: v.price == null ? "" : plainMoney(v.price, cur), placeholder: pr.price == null ? "" : plainMoney(pr.price, cur) }), `Price: ${what}`);
        r.was = named(el("input", { type: "text", className: "money", value: v.compare_at == null ? "" : plainMoney(v.compare_at, cur) }), `Was price: ${what}`);
        r.sku = named(el("input", { type: "text", className: "code", value: v.sku || "", maxLength: 64 }), `SKU: ${what}`);
        r.tax = named(select(TAX_CLASSES, taxOf(v)), `Tax class: ${what}`);
        cells.push(cell(r.price), cell(r.was), cell(r.sku), cell(r.tax));
      } else {
        const price = v.price ?? pr.price;
        cells.push(el("td", { className: "num", textContent: price == null ? "-" : money(price) }),
          el("td", { className: "num", textContent: v.compare_at == null ? "-" : money(v.compare_at) }), cell(v.sku || ""));
        if (owner) cells.push(cell(taxText(v)));
      }
      const stock = cell();
      if (!v.archived && v.tracked) {
        r.stock = named(el("input", { type: "number", min: 0, max: MAX_ON_HAND, step: 1, value: String(v.on_hand ?? 0) }), `On hand: ${what}`);
        stock.append(r.stock);
        if (v.reserved > 0) stock.append(` (${v.reserved} held)`);
      } else if (!v.archived) {
        stock.append("not tracked ", named(button("Track", () => trackStock(pr, v)), `Track ${what}`));
      } else stock.append(stockText(v));
      cells.push(stock);
      if (owner && !v.archived) {
        r.oversell = named(select([["deny", "Stop selling"], ["continue", "Keep selling"]], v.oversell === "continue" ? "continue" : "deny"), `At zero stock: ${what}`);
        r.text = named(el("input", { type: "text", className: "note", size: 18, value: v.oversell_text || "", title: v.oversell_text || "", maxLength: 80, placeholder: "Back-order note" }), `Back-order note: ${what}`);
        cells.push(cell(r.oversell, " ", r.text));
      } else cells.push(cell(stopText(v)));
      const acts = cell();
      acts.append(named(button("History", () => toggleHistory(v.key, data)), `History: ${what}`));
      if (owner && !v.archived) {
        acts.append(" ", named(confirmButton("Archive", "Archive: click again", `Archive ${what}? It stops selling; orders and stock history stay.`,
          () => saveRows(pr.id, [{ key: v.key, archive: true }], "Archived.")), `Archive: ${what}`));
      } else if (owner) {
        acts.append(" ", named(button("Restore", () => saveRows(pr.id, [{ key: v.key, archive: false }], "Restored.")), `Restore: ${what}`));
      }
      cells.push(acts);
      body.append(labelRow(heads, ...cells));
      if (owner && !v.archived) body.append(digitalRow(r, heads.length, cur));
      if (historyOpen.has(v.key)) body.append(historyRow(data, v, heads.length));
      rows.push(r);
    }
    const table = el("table", { className: "stack edit" }, el("thead", {}, el("tr", {}, ...heads.map((h) => th(h, h === "Price" || h === "Was" ? "num" : "")))), body);
    return { rows, table };
  }

  // digitalRow holds what only a digital or gift card variant has: the
  // name-your-price bounds (the "Other" amount of a gift card) and, for a digital
  // variant, its files. It is hidden while the kind is Physical. The files are
  // picked from the private folders of the media library; the server checks them
  // again on save.
  function digitalRow(r, span, cur) {
    const { v, what } = r;
    r.files = [...(v.files || [])];
    r.names = {};
    r.min = named(el("input", { type: "text", className: "money", value: v.pwyw_min == null ? "" : plainMoney(v.pwyw_min, cur) }), `Name your price, minimum: ${what}`);
    r.suggested = named(el("input", { type: "text", className: "money", value: v.pwyw_suggested == null ? "" : plainMoney(v.pwyw_suggested, cur) }), `Name your price, suggested: ${what}`);
    const list = el("ul", { className: "files" });
    const picker = el("div", { className: "panel-box" });
    picker.hidden = true;
    const drawFiles = () => {
      list.replaceChildren(...r.files.map((id) => el("li", {}, r.names[id] || id, " ",
        named(button("Remove", () => { r.files = r.files.filter((x) => x !== id); drawFiles(); }), `Remove file ${r.names[id] || id}: ${what}`))));
    };
    const pick = () => {
      picker.hidden = false;
      const folder = named(el("input", { type: "text", maxLength: 61, placeholder: "Folder, e.g. /Downloads" }), `Folder: ${what}`);
      const found = el("div");
      const show = async (offset) => {
        const q = { offset: String(offset) };
        if (folder.value.trim()) q.folder = folder.value.trim();
        const res = await run(() => api("GET", "/admin/media", null, q));
        if (!res) return;
        const rows = (res.items || []).map((it) => {
          const add = named(button("Add", () => {
            if (r.files.includes(it.id)) return;
            if (r.files.length >= MAX_FILES) { say(`A variant takes at most ${MAX_FILES} files.`, true); return; }
            r.files.push(it.id);
            r.names[it.id] = it.filename;
            drawFiles();
          }), `Add file ${it.filename}: ${what}`);
          return el("div", { className: "row" }, `${it.filename} `, add);
        });
        const kids = rows.length ? rows : [p("No private files here. Upload them to a private folder in Media.", "muted")];
        if (res.next > 0) kids.push(named(button("Next page", () => show(res.next)), `Next page of files: ${what}`));
        found.replaceChildren(...kids);
      };
      picker.replaceChildren(labelled("Folder", folder), " ", named(button("List files", () => show(0)), `List files: ${what}`), found);
      show(0);
    };
    drawFiles();
    const filesCell = el("div", {}, el("strong", { textContent: "Files" }), list,
      named(button("Pick from a private folder", pick), `Pick files: ${what}`), picker);
    const tr = el("tr", { className: "digital" }, el("td", { colSpan: span },
      el("div", { className: "row" }, labelled("Name your price: minimum", r.min), labelled("suggested", r.suggested),
        el("span", { className: "muted", textContent: "Leave the minimum empty for a fixed price." })),
      filesCell));
    const sync = () => {
      tr.hidden = r.kind.value !== "digital" && r.kind.value !== "gift_card";
      filesCell.hidden = r.kind.value !== "digital";
    };
    r.kind.addEventListener("change", sync);
    sync();
    return tr;
  }

  function historyRow(data, v, span) {
    const list = historyList((data.moves || {})[v.key] || []);
    const td = el("td", { colSpan: span }, list);
    return el("tr", { className: "history" }, td);
  }

  function toggleHistory(key, data) {
    if (historyOpen.has(key)) historyOpen.delete(key); else historyOpen.add(key);
    render(data);
  }

  async function trackStock(pr, v) {
    try {
      await api("POST", "/admin/stock", { product_id: pr.id, variant_key: v.key, on_hand: 0, was: v.on_hand, track: true });
    } catch (e) {
      say(e.message, true);
      return;
    }
    await reload(pr.id);
    say("Now tracked, with 0 on hand.");
  }

  async function saveRows(id, rows, done) {
    try {
      for (let i = 0; i < rows.length; i += CHUNK) await api("POST", `/admin/products/${encodeURIComponent(id)}/variants`, { rows: rows.slice(i, i + CHUNK) });
    } catch (e) {
      say(e.message, true);
      await reload(id);
      return false;
    }
    await reload(id);
    say(done);
    return true;
  }

  function render(data) {
    const owner = isOwner();
    const pr = data.product;
    const cur = state.status && state.status.currency;
    const live = data.variants.filter((v) => !v.archived);
    const archived = data.variants.filter((v) => v.archived);
    const out = [el("div", { className: "row between" },
      el("h2", { textContent: `Products: ${pr.name} \u00b7 entry ${pr.status}` }),
      el("span", {}, editContent(pr), " ", button("Back to products", open)))];
    if (data.entry_too_many) {
      out.push(p(`This product has more variants in its entry than the grid allows (${data.max_values || 20} values per option). Reduce them in the entry first.`, "stock-warn"));
      panel().replaceChildren(...out);
      return;
    }
    if (owner) out.push(optionsEditor(data));
    else (data.options || []).forEach((o, i) => out.push(p(`Option ${i + 1} ${o.name}: ${o.values.join(", ")}`)));
    out.push(p(`${live.length} variants \u00b7 cap ${data.cap}`, "muted"));
    out.push(p(factsText(pr, live)));

    const g = grid(data, owner, showArchived ? data.variants : live);

    if (g.rows.length) out.push(bulkBar(g, pr, owner));
    out.push(scrolling(g.table));
    if (archived.length) {
      out.push(button(showArchived ? "Hide archived" : `Show archived (${archived.length})`, () => { showArchived = !showArchived; render(data); }));
    }
    if (g.rows.some((r) => r.stock || r.price)) {
      out.push(el("div", { className: "row" }, named(button("Save changes", () => saveGrid(data, g.rows, cur), { className: "primary" }), `Save changes: ${pr.name}`),
        el("span", { className: "muted", textContent: owner ? "Saves prices, kinds, files, codes, the at-zero rule and stock." : "Saves stock counts." })));
    }
    panel().replaceChildren(...out);
  }

  // factsText is the read-only product line: the kind the variants share or
  // "Per variant", the tax class the same way, the weight.
  function factsText(pr, live) {
    const kinds = new Set(live.map(kindOf));
    const kind = kinds.size > 1 ? "Per variant" : kindText({ kind: [...kinds][0] });
    const classes = new Set(live.map(taxOf));
    const tax = classes.size > 1 ? "Per variant" : taxText({ tax_class: [...classes][0] || "" });
    const weight = pr.weight_g > 0 ? `${pr.weight_g} g` : "-";
    return `Kind ${kind} \u00b7 Tax class ${tax} \u00b7 Weight ${weight}`;
  }

  // editContent opens the content editor where the host supports it.
  function editContent(pr) {
    if (typeof hatamoto.openAdmin !== "function") return el("span", { className: "muted", textContent: "Edit it in Content." });
    const b = named(button("Edit content", async () => {
      let res;
      try { res = await hatamoto.openAdmin({ screen: "entity.edit", id: pr.id }); } catch { res = { ok: false }; }
      if (res && res.ok === false) say("Could not open the editor.", true);
    }), `Edit content: ${pr.name}`);
    return b;
  }

  // bulkBar fills the inputs of the selected rows; Save changes then saves them.
  function bulkBar(g, pr, owner) {
    const bar = el("div", { className: "row bulk" });
    const fields = [];
    const field = (text, key, label) => {
      const input = named(el("input", { type: key === "stock" ? "number" : "text", className: key === "stock" ? "" : "money", min: 0, max: MAX_ON_HAND }), `${label} for selected rows: ${pr.name}`);
      fields.push([key, input]);
      return labelled(text, input);
    };
    if (owner) bar.append(field("Price", "price", "Set price"), field("Was", "was", "Set was price"));
    bar.append(field("Stock", "stock", "Set stock"));
    bar.append(named(button("Apply to selected", () => {
      for (const r of g.rows) {
        if (r.pick && !r.pick.checked) continue;
        for (const [key, input] of fields) {
          if (input.value.trim() !== "" && r[key]) r[key].value = input.value.trim();
        }
      }
      say("Applied. Press Save changes to keep it.");
    }), `Apply to selected rows: ${pr.name}`));
    if (!owner) bar.append(el("span", { className: "muted", textContent: "Applies to every row." }));
    return bar;
  }

  async function saveGrid(data, rows, cur) {
    const pr = data.product;
    const changes = [];
    const stocks = [];
    for (const r of rows) {
      const v = r.v;
      if (r.price) {
        const ch = { key: v.key };
        const field = (input, orig, prop, label) => {
          const text = input.value.trim();
          if (text === (orig == null ? "" : plainMoney(orig, cur))) return true;
          if (text === "") { ch[prop] = null; return true; }
          const n = parseMoney(text, cur);
          if (Number.isNaN(n)) { say(`${r.what}: ${label} needs an amount like 12.50.`, true); return false; }
          ch[prop] = n;
          return true;
        };
        if (!field(r.price, v.price, "price", "the price") || !field(r.was, v.compare_at, "compare_at", "the was price")) return;
        if (r.kind.value !== kindOf(v)) ch.kind = r.kind.value;
        if (r.kind.value === "digital" || r.kind.value === "gift_card") {
          if (!field(r.min, v.pwyw_min, "pwyw_min", "the minimum") || !field(r.suggested, v.pwyw_suggested, "pwyw_suggested", "the suggested amount")) return;
        }
        if (r.kind.value === "digital" && JSON.stringify(r.files) !== JSON.stringify(v.files || [])) ch.files = r.files;
        if (r.sku.value.trim() !== (v.sku || "")) ch.sku = r.sku.value.trim();
        if (r.tax.value !== taxOf(v)) ch.tax_class = r.tax.value;
        const os = r.oversell.value;
        if (os !== (v.oversell === "continue" ? "continue" : "deny")) ch.oversell = os;
        if (r.text.value !== (v.oversell_text || "")) ch.oversell_text = r.text.value;
        if (Object.keys(ch).length > 1) changes.push(ch);
      }
      if (r.stock && r.stock.value.trim() !== String(v.on_hand ?? 0)) {
        if (!/^\d{1,5}$/.test(r.stock.value.trim())) { say(`${r.what}: enter a whole number from 0 to 99999.`, true); return; }
        stocks.push({ v, on_hand: Number(r.stock.value.trim()) });
      }
    }
    if (!changes.length && !stocks.length) { say("Nothing to save."); return; }
    let failed = "";
    try {
      for (let i = 0; i < changes.length; i += CHUNK) await api("POST", `/admin/products/${encodeURIComponent(pr.id)}/variants`, { rows: changes.slice(i, i + CHUNK) });
    } catch (e) { failed = e.message; }
    if (!failed) {
      for (const s of stocks) {
        try {
          await api("POST", "/admin/stock", { product_id: pr.id, variant_key: s.v.key, on_hand: s.on_hand, was: s.v.on_hand, track: true });
        } catch (e) { failed = `${s.v.label}: ${e.message}`; break; }
      }
    }
    await reload(pr.id);
    if (failed) say(failed, true); else say("Saved.");
  }

  return { open, openProduct };
})();
