// Shop admin page, Orders tab: the work queues, the order detail with the
// fulfilment steps, refund and cancel (owner), the packing slip and the CSV
// (owner). The frame cannot print or download: the slip is shown in the page
// (print it from the browser) and the CSV in a box to copy.
const OrdersTab = (() => {
  const SUBTABS = [["to_pack", "To pack"], ["to_collect", "To collect"], ["shipped", "Shipped"], ["withdrawals", "Withdrawals"], ["all", "All"]];
  const STATUS = {
    paid: "paid", paid_short: "paid, short of stock", shipped: "shipped", ready: "ready to collect",
    collected: "collected", refunded: "refunded", cancelled: "cancelled", pending: "checkout open",
  };
  const WITHDRAWAL = { received: "received", handled: "handled" };
  const COUNTED = ["to_pack", "to_collect", "withdrawals"];
  const CSV_HINT = "Copy it (Ctrl+C) into a spreadsheet. The page cannot download a file.";
  const PRINT_HINT = "Print this page from your browser (Ctrl+P or \u2318P). Only the slip is printed.";

  const panel = () => $("#panel-orders");
  let current = "to_pack";
  let extraBox = el("div"); // refund, cancel and CSV forms open here

  function statusText(s) { return STATUS[s] || s; }

  // ref is the order number, or a label for a checkout that has none yet.
  function ref(o) { return o.ref || `Checkout ${o.id}`; }

  function flag(row) {
    return row.address_check ? el("span", { className: "cart-flag is-address-check", textContent: "paid, check address" }) : null;
  }

  function label(key, name, counts) {
    return COUNTED.includes(key) ? `${name} (${counts[key] || 0})` : name;
  }

  async function open(tab = current) {
    current = tab;
    $("#slip").hidden = true;
    panel().hidden = false;
    const data = await run(() => api("GET", "/admin/orders", null, { tab }));
    if (!data) return;
    const counts = data.counts || {};
    const head = el("div", { className: "row between" });
    const subs = el("div", { className: "subtabs" });
    for (const [key, name] of SUBTABS) {
      subs.append(button(label(key, name, counts), () => open(key), { className: key === tab ? "active" : "" }));
    }
    head.append(subs);
    if (isOwner()) head.append(button("Export CSV", csv));
    const body = el("tbody");
    const rows = data.rows || [];
    const out = [head];
    if (!rows.length) out.push(p("Nothing here.", "muted"));
    else {
      const table = tab === "withdrawals" ? withdrawalTable(body) : orderTable(body);
      fill(body, rows, tab);
      out.push(scrolling(table));
      if (data.next) out.push(moreButton(body, tab, data.next));
    }
    extraBox = el("div");
    out.push(extraBox);
    panel().replaceChildren(...out);
  }

  const ORDER_HEADS = ["Order", "Customer", "Items", "Method", "Total", "Status"];
  const WITHDRAWAL_HEADS = ["Order", "Requested", "Items", "Status", "Reason"];

  function orderTable(body) {
    return el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...ORDER_HEADS.map((h) => th(h, h === "Items" || h === "Total" ? "num" : "")))), body);
  }

  function withdrawalTable(body) {
    return el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...WITHDRAWAL_HEADS.map((h) => th(h)))), body);
  }

  function fill(body, rows, tab) {
    for (const r of rows) body.append(tab === "withdrawals" ? withdrawalRow(r) : orderRow(r));
  }

  function orderLink(r) {
    return button(ref(r), () => detail(r.id), { className: "link" });
  }

  function orderRow(r) {
    const first = el("td", { className: "order-cell" }, orderLink(r), " ", el("span", { className: "muted small", textContent: when(r.paid_at) }));
    const method = r.method === "collection" ? "Collect" : r.rate_name || "Delivery";
    const status = cell(statusText(r.status));
    const f = flag(r);
    if (f) status.append(" ", f);
    return labelRow(ORDER_HEADS, first, cell(r.name || r.email || ""), el("td", { className: "num", textContent: String(r.items) }),
      cell(method), el("td", { className: "num", textContent: money(r.total, r.currency) }), status);
  }

  function withdrawalRow(r) {
    const w = r.withdrawal || {};
    return labelRow(WITHDRAWAL_HEADS, cell(orderLink(r)), cell(when(w.requested_at)), cell(withdrawnText(w.lines)), cell(WITHDRAWAL[w.status] || w.status || ""), cell(w.reason || ""));
  }

  // withdrawnText lists the withdrawn lines, [{pos, qty, name, variant_label}].
  function withdrawnText(lines) {
    return (lines || []).map((l) => `${l.qty} \u00d7 ${l.variant_label ? `${l.name}, ${l.variant_label}` : l.name || `line ${l.pos}`}`).join("; ");
  }

  function moreButton(body, tab, next) {
    const b = button("More", async () => {
      const data = await run(() => api("GET", "/admin/orders", null, { tab, before: String(next) }));
      if (!data) return;
      fill(body, data.rows || [], tab);
      if (data.next) next = data.next;
      else b.hidden = true;
    });
    return b;
  }

  // ---- Detail

  function addressLines(o) {
    const city = [o.ship_city, o.ship_state, o.ship_postal_code].filter(Boolean).join(" ");
    return [o.ship_name, o.ship_line1, o.ship_line2, city, o.ship_country].filter(Boolean);
  }

  function field(dl, name, value) {
    if (!value) return;
    dl.append(el("dt", { textContent: name }), el("dd", { textContent: value }));
  }

  async function detail(id) {
    const o = await run(() => api("GET", `/admin/orders/${id}`));
    if (!o) return;
    const title = el("h2", {}, `${ref(o)} ${statusText(o.status)}`);
    const out = [button("Back to orders", () => open(current), { className: "link" }), title];
    if (o.address_check) {
      title.append(" ", flag(o));
      out.push(p(`The address is outside this zone's regions${o.region ? ` (${o.region})` : ""}. Check it, then refund or offer collection.`, "notice error"));
    }
    const left = el("dl", { className: "fields" });
    field(left, "Customer", o.name);
    field(left, "Email", o.email);
    field(left, "Phone", o.phone);
    if (o.method === "collection") {
      const pk = o.pickup || {};
      field(left, "Collect from", [pk.name, pk.address].filter(Boolean).join(", "));
    } else {
      field(left, "Ship to", addressLines(o).join(", "));
      field(left, "Region", o.region);
      field(left, "Delivery", o.rate_name);
    }
    field(left, "Paid", when(o.paid_at));
    field(left, "Total", money(o.total, o.currency));
    if (o.refunded_amount > 0) field(left, "Refunded", money(o.refunded_amount, o.currency));
    if (o.tracking_url) field(left, "Tracking", o.tracking_url);
    const lines = el("tbody");
    for (const l of o.lines || []) {
      const name = l.variant_label ? `${l.name}, ${l.variant_label}` : l.name;
      lines.append(el("tr", {}, cell(`${name}${l.sku ? ` (${l.sku})` : ""}`), el("td", { className: "num", textContent: String(l.qty) })));
    }
    const right = el("div", {}, scrolling(el("table", {}, el("thead", {}, el("tr", {}, th("Item"), th("Qty", "num"))), lines)));
    if (o.note) right.append(p(`Note: ${o.note}`));
    out.push(el("div", { className: "detail" }, left, right));
    for (const w of o.withdrawals || []) out.push(p(`Withdrawal ${when(w.requested_at)}: ${WITHDRAWAL[w.status] || w.status}${w.lines && w.lines.length ? `, ${withdrawnText(w.lines)}` : ""}${w.reason ? `, ${w.reason}` : ""}`, "muted"));
    extraBox = el("div");
    out.push(actions(o, extraBox), extraBox);
    panel().replaceChildren(...out);
  }

  // step posts a fulfilment step and shows the order again.
  async function step(o, path, body, done) {
    const res = await run(() => api("POST", `/admin/orders/${o.id}/${path}`, body));
    if (!res) return;
    await detail(o.id);
    say(done);
  }

  function actions(o, extra) {
    const row = el("div", { className: "row" });
    const open_ = o.status === "paid" || o.status === "paid_short";
    if (o.method === "delivery" && open_) {
      const url = el("input", { type: "text", className: "wide", maxLength: 500, placeholder: "https://" });
      row.append(labelled("Tracking link", url), button("Mark shipped", () => step(o, "ship", { tracking_url: url.value.trim() }, "Marked shipped."), { className: "primary" }));
    }
    if (o.method === "collection") {
      if (open_) row.append(button("Ready", () => step(o, "ready", {}, "Marked ready to collect."), { className: "primary" }));
      if (open_ || o.status === "ready") row.append(button("Collected", () => step(o, "collected", {}, "Marked collected.")));
    }
    if (o.number > 0) row.append(button("Packing slip", () => slip(o.id, false)));
    if (isOwner() && o.can_refund) row.append(button("Refund", () => refundForm(o, extra)));
    if (isOwner() && o.can_cancel) row.append(button("Cancel order", () => cancelForm(o, extra)));
    return row;
  }

  function stockable(o) { return o.hold_state === "sold" && o.status !== "paid_short"; }

  function remaining(o) { return Math.max(0, (o.paid_amount || 0) - (o.refunded_amount || 0)); }

  // refundForm asks for the amount (all by default) and which units go back to stock.
  function refundForm(o, extra) {
    const rest = remaining(o);
    const kind = select([["full", "Full (what is left)"], ["part", "Part"]], "full");
    const amount = el("input", { type: "text", className: "money", value: plainMoney(rest, o.currency), disabled: true });
    kind.addEventListener("change", () => {
      amount.disabled = kind.value === "full";
      if (kind.value === "full") amount.value = plainMoney(rest, o.currency);
    });
    const back = el("input", { type: "checkbox" });
    const qtys = [];
    const list = el("div", { hidden: true });
    for (const l of o.lines || []) {
      const max = l.qty - (l.restocked || 0);
      if (!l.tracked || max <= 0) continue;
      const q = el("input", { type: "number", min: 0, max, step: 1, value: String(max) });
      qtys.push([l.pos, q, max]);
      list.append(labelled(`${l.name}${l.variant_label ? `, ${l.variant_label}` : ""}: put back`, q), " ");
    }
    back.addEventListener("change", () => { list.hidden = !back.checked; });
    const form = el("div", { className: "panel-box" }, p(`Left to refund: ${money(rest, o.currency)}`),
      labelled("Refund", kind), " ", labelled("Amount", amount));
    if (stockable(o) && qtys.length) form.append(el("div", {}, labelled("Put items back in stock", back), list));
    form.append(confirmButton("Refund", "Confirm refund", "Click Confirm refund to send the money back through Stripe.", async () => {
      const minor = kind.value === "full" ? rest : parseMoney(amount.value, o.currency);
      if (!(minor >= 1 && minor <= rest)) { say(`Enter an amount from ${money(1, o.currency)} to ${money(rest, o.currency)}.`, true); return; }
      const restock = [];
      if (back.checked) {
        for (const [pos, q, max] of qtys) {
          const n = Number(q.value);
          if (!Number.isInteger(n) || n < 0 || n > max) { say("Put back a whole number of items, no more than were sold.", true); return; }
          if (n > 0) restock.push({ pos, qty: n });
        }
      }
      await step(o, "refund", { amount: minor, restock }, "Refunded.");
    }));
    extra.replaceChildren(form);
  }

  // cancelForm cancels a checkout, or a paid order with its refund and stock in one step.
  function cancelForm(o, extra) {
    const rest = remaining(o);
    const form = el("div", { className: "panel-box" });
    const refund = el("input", { type: "checkbox", checked: true });
    const back = el("input", { type: "checkbox" });
    if (o.status !== "pending" && rest > 0) form.append(el("div", {}, labelled(`Refund what is left (${money(rest, o.currency)})`, refund)));
    if (stockable(o)) form.append(el("div", {}, labelled("Put items back in stock", back)));
    form.append(confirmButton("Cancel order", "Confirm cancel", "Click Confirm cancel to cancel this order.", () =>
      step(o, "cancel", { refund: refund.checked && rest > 0, restock: back.checked }, "Order cancelled.")));
    extra.replaceChildren(form);
  }

  // ---- Slip and CSV

  function slipAddress(s) {
    if (s.pickup) return [`Collect from ${s.pickup.name}`, s.pickup.address].filter(Boolean);
    const a = s.ship || {};
    return [a.name, a.line1, a.line2, [a.city, a.state, a.postal_code].filter(Boolean).join(" "), a.country, a.phone].filter(Boolean);
  }

  async function slip(id, hidePrices) {
    const data = await run(() => api("GET", `/admin/orders/${id}/slip`, null, { hide_prices: hidePrices ? "1" : "0" }));
    if (!data) return;
    const s = data.slip;
    const hide = el("input", { type: "checkbox", checked: hidePrices });
    hide.addEventListener("change", () => slip(id, hide.checked));
    const controls = el("div", { className: "noprint" },
      button("Back", () => { $("#slip").hidden = true; panel().hidden = false; }, { className: "link" }),
      p(PRINT_HINT, "muted"), labelled("Hide prices", hide));
    const head = [el("h2", { textContent: `Packing slip ${s.ref}` }), p(s.date)];
    head.push(el("div", { className: "slip-address" }, ...slipAddress(s).map((line) => el("div", { textContent: line }))));
    const tbody = el("tbody");
    for (const l of s.lines || []) {
      let name = l.variant ? `${l.name}, ${l.variant}` : l.name;
      if (l.backorder) name += ` (${l.backorder})`;
      const row = el("tr", {}, cell(name), cell(l.sku || ""), el("td", { className: "num", textContent: `\u00d7 ${l.qty}` }));
      if (l.unit !== undefined && s.totals) row.append(el("td", { className: "num", textContent: money(l.unit, s.totals.currency) }));
      tbody.append(row);
    }
    const out = [controls, ...head, el("table", {}, tbody)];
    if (s.totals) {
      const t = s.totals;
      out.push(p(`Items ${money(t.items, t.currency)}, delivery ${money(t.shipping, t.currency)}, total ${money(t.total, t.currency)}`));
    }
    if (s.note) out.push(p(`Note: ${s.note}`));
    panel().hidden = true;
    $("#slip").replaceChildren(...out);
    $("#slip").hidden = false;
  }

  // csv fetches the order list as text into a box to copy (owner).
  async function csv() {
    if (!isOwner()) return;
    const res = await run(async () => {
      const r = await hatamoto.route("GET", "/admin/orders.csv", null);
      if (r.status >= 400) {
        let msg = `HTTP ${r.status}`;
        try { msg = JSON.parse(r.body || "{}").error || msg; } catch { /* not JSON */ }
        throw new Error(msg);
      }
      return r;
    });
    if (!res) return;
    const box = el("textarea", { readOnly: true, rows: 8, value: res.body || "" });
    box.addEventListener("click", () => box.select());
    extraBox.replaceChildren(el("div", { className: "panel-box" }, p(CSV_HINT, "muted"), box));
    say("Orders ready to copy.");
  }

  return { open };
})();
