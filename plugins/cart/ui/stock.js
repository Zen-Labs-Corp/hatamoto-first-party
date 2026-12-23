// Shop admin page, Stock tab: one row per variant with the on-hand count to
// edit in place, track or stop tracking, and the low and sold-out state. The
// alert threshold and hour are shown here but changed in Settings.
const StockTab = (() => {
  const STATE = { ok: "ok", low: "low", "sold out": "sold out", untracked: "not tracked", unset: "not tracked" };
  const MAX_ON_HAND = 99999;
  const CONFLICT = "Max per order does not fit the step or minimum; fix it in the product";

  const HEADS = ["Product", "Variant", "SKU", "On hand", "In carts", "Status"];

  const panel = () => $("#panel-stock");
  // moveCache holds the moves of a product (GET /admin/products/{id}) once read.
  const moveCache = new Map();
  let csvBox = el("div");

  async function open() {
    const data = await run(() => api("GET", "/admin/stock"));
    if (!data) return;
    const head = el("div", { className: "row between" }, el("h2", { textContent: "Stock" }),
      el("span", { textContent: `${data.low} low`, className: data.low > 0 ? "stock-warn" : "muted" }));
    const body = el("tbody");
    moveCache.clear();
    for (const r of data.rows || []) body.append(...row(r));
    csvBox = el("div"); // the copy box of a host without downloads opens here
    if (isOwner()) head.append(button("Download CSV", () => downloadCSV("/admin/stock.csv", {}, csvBox)));
    const out = [head, csvBox];
    if (!(data.rows || []).length) out.push(p("No products yet. Add them in Content.", "muted"));
    else {
      out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...HEADS.map((h) => th(h, h === "In carts" ? "num" : "")))), body)));
    }
    out.push(p(`Low-stock alert at ${data.threshold} \u00b7 Daily email at ${data.hour} UTC (change in Settings)`, "muted"));
    out.push(p("Edit products in Content.", "muted"));
    panel().replaceChildren(...out);
  }

  function post(r, body) {
    return api("POST", "/admin/stock", { product_id: r.product_id, variant_key: r.variant_key, ...body });
  }

  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };

  function row(r) {
    const what = r.variant ? `${r.product}, ${r.variant}` : r.product;
    const msg = el("span", { className: "stock-warn" });
    const name = cell(r.product);
    if (r.rules_conflict) name.append(el("div", { className: "stock-warn", textContent: CONFLICT }));
    if (r.no_weight) name.append(" ", el("span", { className: "badge", textContent: "No weight" }));
    const onHand = cell();
    const act = async (body, done) => {
      msg.textContent = "";
      try {
        await post(r, body);
      } catch (e) {
        msg.textContent = e.message;
        return;
      }
      await open();
      say(done);
    };
    const tracked = r.tracked && r.state !== "untracked";
    if (tracked) {
      const input = named(el("input", { type: "number", min: 0, max: MAX_ON_HAND, step: 1, value: String(r.on_hand ?? 0) }), `On hand: ${what}`);
      onHand.append(input, " ",
        named(button("Save", () => {
          if (!/^\d{1,5}$/.test(String(input.value).trim())) { msg.textContent = "Enter a whole number from 0 to 99999."; return Promise.resolve(); }
          return act({ on_hand: Number(input.value), was: r.on_hand, track: true }, "Saved.");
        }), `Save ${what}`), " ", named(button("Stop tracking", () => act({ was: r.on_hand, track: false }, "Stopped tracking.")), `Stop tracking ${what}`), " ", msg);
    } else {
      onHand.append("not tracked ", named(button("Track", () => act({ on_hand: 0, was: r.on_hand, track: true }, "Now tracked, with 0 on hand.")), `Track ${what}`), " ", msg);
    }
    const history = el("tr", { className: "history", hidden: true });
    const status = cell(STATE[r.state] || r.state, " ", named(button("History", () => toggleHistory(r, history)), `History: ${what}`));
    const main = labelRow(HEADS, name, cell(r.variant || "-"), cell(r.sku || ""), onHand,
      el("td", { className: "num", textContent: String(r.in_carts) }), status);
    return [main, history];
  }

  // toggleHistory shows the newest 20 stock moves of a row under it. The moves
  // of a product come with its product read (moves=1: a read that never imports),
  // fetched once per product.
  async function toggleHistory(r, tr) {
    if (!tr.hidden) { tr.hidden = true; return; }
    if (!moveCache.has(r.product_id)) {
      const data = await run(() => api("GET", `/admin/products/${encodeURIComponent(r.product_id)}`, null, { moves: "1" }));
      if (!data) return;
      moveCache.set(r.product_id, data.moves || {});
    }
    tr.replaceChildren(el("td", { colSpan: HEADS.length }, historyList(moveCache.get(r.product_id)[r.variant_key] || [])));
    tr.hidden = false;
  }

  return { open };
})();
