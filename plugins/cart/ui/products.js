// Shop admin page, Products tab: the product list and, for one product, its
// options and the variant grid. Text is set with textContent or value only.
const ProductsTab = (() => {
  const LIST_HEADS = ["Product", "Status", "Variants", "Options", ""];
  const GRID_HEADS = ["Variant", "Price", "Was", "SKU", "Stock", "At zero"];

  const panel = () => $("#panel-products");
  let showArchived = false;

  async function open() {
    const data = await run(() => api("GET", "/admin/products"));
    if (!data) return;
    const out = [el("h2", { textContent: "Products" })];
    const items = data.products || [];
    if (!items.length) out.push(p("No products yet. Add them in Content.", "muted"));
    else {
      const body = el("tbody");
      for (const it of items) {
        const openBtn = button("Open", () => openProduct(it.id));
        openBtn.setAttribute("aria-label", `Open ${it.name}`);
        body.append(labelRow(LIST_HEADS, cell(it.name), cell(it.status), el("td", { className: "num", textContent: String(it.variants) }),
          cell((it.options || []).join(", ") || "-"), cell(openBtn)));
      }
      out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...LIST_HEADS.map((h) => th(h, h === "Variants" ? "num" : "")))), body)));
    }
    panel().replaceChildren(...out);
  }

  async function openProduct(id) {
    const data = await run(() => api("GET", `/admin/products/${encodeURIComponent(id)}`));
    if (!data) return;
    showArchived = false;
    render(data);
  }

  const stopText = (v) => (v.oversell === "continue" ? "Keep selling" : "Stop selling");

  function stockText(v) {
    if (!v.tracked) return "not tracked";
    return v.reserved > 0 ? `${v.on_hand ?? 0} (${v.reserved} held)` : String(v.on_hand ?? 0);
  }

  function gridRow(data, v) {
    const base = data.product.price;
    const price = v.price ?? base;
    return labelRow(GRID_HEADS, cell(v.archived ? `${v.label} (archived)` : v.label), el("td", { className: "num", textContent: price == null ? "-" : money(price) }),
      el("td", { className: "num", textContent: v.compare_at == null ? "-" : money(v.compare_at) }),
      cell(v.sku || ""), cell(stockText(v)), cell(stopText(v)));
  }

  function render(data) {
    const pr = data.product;
    const live = data.variants.filter((v) => !v.archived);
    const archived = data.variants.filter((v) => v.archived);
    const out = [el("div", { className: "row between" },
      el("h2", { textContent: `Products: ${pr.name} \u00b7 entry ${pr.status}` }),
      button("Back to products", open))];
    (data.options || []).forEach((o, i) => out.push(p(`Option ${i + 1} ${o.name}: ${o.values.join(", ")}`)));
    out.push(p(`${live.length} variants \u00b7 cap ${data.cap}`, "muted"));
    const shown = showArchived ? data.variants : live;
    const body = el("tbody");
    for (const v of shown) body.append(gridRow(data, v));
    out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...GRID_HEADS.map((h) => th(h, h === "Price" || h === "Was" ? "num" : "")))), body)));
    if (archived.length) {
      out.push(button(showArchived ? "Hide archived" : `Show archived (${archived.length})`, () => { showArchived = !showArchived; render(data); }));
    }
    panel().replaceChildren(...out);
  }

  return { open, openProduct };
})();
