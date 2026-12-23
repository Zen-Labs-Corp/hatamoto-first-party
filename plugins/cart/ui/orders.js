// Shop admin page, Orders tab: the work queues, search and filters, bulk ship
// and bulk packing slips, the order detail with parcels, timeline, staff notes
// and tags, refund and cancel (owner), the packing slip and the CSV (owner).
// The frame cannot print or download: slips are shown in the page (print them
// from the browser) and the CSV in a box to copy.
const OrdersTab = (() => {
  const SUBTABS = [["to_pack", "To pack"], ["partly_shipped", "Partly shipped"], ["to_collect", "To collect"], ["shipped", "Shipped"], ["not_paid", "Not paid"], ["withdrawals", "Withdrawals"], ["all", "All"]];
  const STATUS = {
    paid: "paid", paid_short: "paid, short of stock", partly_shipped: "partly shipped", shipped: "shipped", ready: "ready to collect",
    collected: "collected", refunded: "refunded", cancelled: "cancelled", pending: "checkout open", expired: "checkout expired",
  };
  const WITHDRAWAL = { received: "received", handled: "handled" };
  const COUNTED = ["to_pack", "partly_shipped", "to_collect", "withdrawals"];
  const MAX_SELECT = 50;
  const SLIP_PARALLEL = 4;
  const REMINDER = { waiting: "reminder due", queued: "reminder queued", sent: "reminder sent", unsubscribed: "unsubscribed" };
  const FILTER_STATUSES = ["paid", "paid_short", "partly_shipped", "shipped", "ready", "collected", "refunded", "cancelled", "pending"];
  const CAN_SHIP = ["paid", "paid_short", "partly_shipped"];
  const CSV_HINT = "Copy it (Ctrl+C) into a spreadsheet. The page cannot download a file.";
  const PRINT_HINT = "Print this page from your browser (Ctrl+P or \u2318P). Only the slip is printed.";

  const panel = () => $("#panel-orders");
  let current = "to_pack";
  let extraBox = el("div"); // refund, cancel and CSV forms open here
  let filters = {}; // the search of the All tab: q, from, to, status, tag, code
  let counts = {};
  let selected = new Map(); // order id -> ref, for the bulk bar

  function statusText(s) { return STATUS[s] || s; }

  // ref is the order number, or a label for a checkout that has none yet.
  function ref(o) { return o.ref || `Checkout ${o.id}`; }

  function flag(row) {
    return row.address_check ? el("span", { className: "cart-flag is-address-check", textContent: "paid, check address" }) : null;
  }

  function label(key, name, counts) {
    return COUNTED.includes(key) ? `${name} (${counts[key] || 0})` : name;
  }

  // open shows a queue. Switching tabs drops the search; a search keeps it.
  async function open(tab = current, search = {}) {
    current = tab;
    filters = tab === "all" ? search : {};
    selected = new Map();
    $("#slip").hidden = true;
    panel().hidden = false;
    const data = await run(() => api("GET", "/admin/orders", null, { tab, ...filters }));
    if (!data) return;
    counts = data.counts || counts;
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
    if (tab === "all") out.push(searchForm());
    if (!rows.length) out.push(p(tab === "not_paid" ? "No unpaid checkouts in the last 30 days." : "Nothing here.", "muted"));
    else {
      const bulk = tab === "withdrawals" || tab === "not_paid" ? null : bulkBar();
      if (bulk) out.push(bulk);
      const table = tab === "withdrawals" ? withdrawalTable(body) : tab === "not_paid" ? notPaidTable(body) : orderTable(body);
      fill(body, rows, tab);
      out.push(scrolling(table));
      if (data.next) out.push(moreButton(body, tab, data.next));
    }
    extraBox = el("div");
    out.push(extraBox);
    panel().replaceChildren(...out);
  }

  // searchForm is the filter row of the All tab.
  function searchForm() {
    const q = el("input", { type: "text", className: "wide", maxLength: 100, value: filters.q || "" });
    const from = el("input", { type: "date", value: filters.from || "" });
    const to = el("input", { type: "date", value: filters.to || "" });
    const status = select([["", "Any status"], ...FILTER_STATUSES.map((s) => [s, statusText(s)])], filters.status || "");
    const tag = el("input", { type: "text", maxLength: 30, value: filters.tag || "" });
    const code = el("input", { type: "text", maxLength: 32, value: filters.code || "" });
    const go = () => {
      const f = { q: q.value.trim(), from: from.value, to: to.value, status: status.value, tag: tag.value.trim(), code: code.value.trim() };
      return open("all", Object.fromEntries(Object.entries(f).filter(([, v]) => v)));
    };
    return el("div", { className: "panel-box search" },
      el("div", { className: "row" }, labelled("Search: number, name, email", q), labelled("From", from), labelled("To", to),
        labelled("Status", status), labelled("Tag", tag), labelled("Discount code", code), button("Search", go, { className: "primary" }),
        button("Clear", () => open("all"))));
  }

  // ---- Bulk bar: ship and print slips for the ticked orders

  function bulkBar() {
    const ship = button("Mark shipped (0)", bulkShip);
    const slips = button("Print slips (0)", () => bulkSlips(false));
    ship.disabled = slips.disabled = true;
    bulkButtons = [[ship, "Mark shipped"], [slips, "Print slips"]];
    return el("div", { className: "row bulk" }, ship, slips);
  }
  let bulkButtons = [];

  function refreshBulk() {
    for (const [b, text] of bulkButtons) {
      b.textContent = `${text} (${selected.size})`;
      b.disabled = selected.size === 0;
    }
  }

  function pickBox(o) {
    const box = el("input", { type: "checkbox", checked: selected.has(o.id) });
    box.addEventListener("change", () => {
      if (!box.checked) selected.delete(o.id);
      else if (selected.size >= MAX_SELECT) { box.checked = false; say(`Select at most ${MAX_SELECT} orders.`, true); return; }
      else selected.set(o.id, ref(o));
      refreshBulk();
    });
    return el("label", { className: "pick-box" }, box, el("span", { className: "sr", textContent: `Select ${ref(o)}` }));
  }

  async function bulkShip() {
    const ids = [...selected.keys()];
    const res = await run(() => api("POST", "/admin/orders/ship", { ids }));
    if (!res) return;
    await open(current, filters);
    say(`Shipped ${(res.shipped || []).length}, skipped ${(res.skipped || []).length}. Skipped orders were collection orders, already shipped or not paid.`);
  }

  // bulkSlips stacks the slip of each ticked order into the slip view, one
  // page each. It reuses the per-order slip route, SLIP_PARALLEL at a time.
  async function bulkSlips(hidePrices) {
    const ids = [...selected.keys()];
    const slips = new Array(ids.length);
    let next = 0;
    let failed = false;
    const work = async () => {
      while (next < ids.length && !failed) {
        const i = next++;
        const data = await run(() => api("GET", `/admin/orders/${ids[i]}/slip`, null, { hide_prices: hidePrices ? "1" : "0" }));
        if (!data) { failed = true; return; }
        slips[i] = data.slip;
      }
    };
    await Promise.all(Array.from({ length: Math.min(SLIP_PARALLEL, ids.length) }, work));
    if (failed) return;
    const hide = el("input", { type: "checkbox", checked: hidePrices });
    hide.addEventListener("change", () => bulkSlips(hide.checked));
    const controls = el("div", { className: "noprint" },
      button("Back", () => { $("#slip").hidden = true; panel().hidden = false; }, { className: "link" }),
      p(PRINT_HINT, "muted"), labelled("Hide prices", hide));
    show(controls, ...slips.map((s) => el("div", { className: "slip slip-break" }, ...slipParts(s))));
  }

  function show(...nodes) {
    panel().hidden = true;
    $("#slip").replaceChildren(...nodes);
    $("#slip").hidden = false;
  }

  const ORDER_HEADS = ["Order", "Customer", "Items", "Method", "Total", "Status"];
  const WITHDRAWAL_HEADS = ["Order", "Requested", "Items", "Status", "Reason"];

  function orderTable(body) {
    return el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...ORDER_HEADS.map((h) => th(h, h === "Items" || h === "Total" ? "num" : "")))), body);
  }

  const NOT_PAID_HEADS = ["Checkout", "Email", "Items", "Total", "Reminder", "Action"];

  function notPaidTable(body) {
    return el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...NOT_PAID_HEADS.map((h) => th(h, h === "Total" ? "num" : "")))), body);
  }

  function withdrawalTable(body) {
    return el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...WITHDRAWAL_HEADS.map((h) => th(h)))), body);
  }

  function fill(body, rows, tab) {
    for (const r of rows) body.append(tab === "withdrawals" ? withdrawalRow(r) : tab === "not_paid" ? notPaidRow(r) : orderRow(r));
  }

  function orderLink(r) {
    return button(ref(r), () => detail(r.id), { className: "link" });
  }

  function orderRow(r) {
    const first = el("td", { className: "order-cell" }, pickBox(r), orderLink(r), " ", el("span", { className: "muted small", textContent: when(r.paid_at) }));
    const method = r.method === "collection" ? "Collect" : r.rate_name || "Delivery";
    const status = cell(statusText(r.status));
    const f = flag(r);
    if (f) status.append(" ", f);
    return labelRow(ORDER_HEADS, first, cell(r.name || r.email || ""), el("td", { className: "num", textContent: String(r.items) }),
      cell(method), el("td", { className: "num", textContent: money(r.total, r.currency) }), status);
  }

  // notPaidRow is a checkout that ended without payment. The only action is Open.
  function notPaidRow(r) {
    const reminder = r.reminder === "sent" && r.reminder_sent_at ? `${REMINDER.sent} ${when(r.reminder_sent_at)}` : REMINDER[r.reminder] || "";
    return labelRow(NOT_PAID_HEADS, cell(`${ref(r)} ${statusText(r.status)}, ${when(r.created_at)}`), cell(r.email || ""), cell(r.item_text || `${r.items} items`),
      el("td", { className: "num", textContent: money(r.total, r.currency) }), cell(reminder), cell(button("Open", () => detail(r.id), { className: "link" })));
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
      const data = await run(() => api("GET", "/admin/orders", null, { tab, ...filters, before: String(next) }));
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
    const out = [button("Back to orders", () => open(current, filters), { className: "link" }), title];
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
    } else if (o.method !== "digital") {
      field(left, "Ship to", addressLines(o).join(", "));
      field(left, "Region", o.region);
      field(left, "Delivery", o.rate_name);
    }
    field(left, "Paid", when(o.paid_at));
    if (o.discount_total > 0) field(left, "Discount", `${o.discount_code || "Offer"} -${money(o.discount_total, o.currency)}`);
    field(left, "Total", money(o.total, o.currency));
    if (o.giftcard_total > 0) {
      field(left, "Paid by gift card", `${money(o.giftcard_total, o.currency)}${o.giftcard_last4 ? ` (••••${o.giftcard_last4})` : ""}`);
      field(left, "Paid by card (Stripe)", money(o.paid_amount || 0, o.currency));
    }
    if (o.refunded_amount > 0) field(left, "Refunded", money(o.refunded_amount, o.currency));
    if (o.tracking_url) field(left, "Tracking", o.tracking_url);
    const canShip = o.method === "delivery" && CAN_SHIP.includes(o.status);
    const shipQty = [];
    const lines = el("tbody");
    for (const l of o.lines || []) {
      const name = l.variant_label ? `${l.name}, ${l.variant_label}` : l.name;
      const net = l.discount > 0 ? `, net ${money(l.net, o.currency)}` : "";
      const row = el("tr", {}, cell(`${name}${l.sku ? ` (${l.sku})` : ""}${net}`), el("td", { className: "num", textContent: String(l.qty) }),
        cell(shippedText(l, o.fulfilments)));
      if (canShip) {
        const left = l.left || 0;
        const q = el("input", { type: "number", min: 0, max: left, step: 1, value: String(left), disabled: left === 0 });
        shipQty.push([l.pos, q, left]);
        row.append(el("td", { className: "num" }, labelled(`Ship qty: ${name}`, q)));
      }
      lines.append(row);
    }
    const heads = [th("Item"), th("Qty", "num"), th("Shipped")];
    if (canShip) heads.push(th("Ship qty", "num"));
    const right = el("div", {}, scrolling(el("table", {}, el("thead", {}, el("tr", {}, ...heads)), lines)));
    if (o.note) right.append(p(`Note: ${o.note}`));
    const dls = downloadsBox(o);
    if (dls) right.append(dls);
    out.push(el("div", { className: "detail" }, left, right));
    for (const w of o.withdrawals || []) out.push(p(`Withdrawal ${when(w.requested_at)}: ${WITHDRAWAL[w.status] || w.status}${w.lines && w.lines.length ? `, ${withdrawnText(w.lines)}` : ""}${w.reason ? `, ${w.reason}` : ""}`, "muted"));
    extraBox = el("div");
    out.push(actions(o, extraBox, shipQty), extraBox, timeline(o), tagsEditor(o), noteForm(o));
    panel().replaceChildren(...out);
  }

  // downloadsBox lists the files of each digital line with their uses and expiry;
  // the owner can give a line's downloads back. Null when the order has none.
  function downloadsBox(o) {
    const byPos = new Map();
    for (const d of o.downloads || []) byPos.set(d.pos, [...(byPos.get(d.pos) || []), d]);
    if (!byPos.size) return null;
    const box = el("div", {}, el("h3", { textContent: "Downloads" }));
    for (const [pos, files] of byPos) {
      const l = (o.lines || []).find((x) => x.pos === pos) || {};
      const name = l.variant_label ? `${l.name}, ${l.variant_label}` : l.name || `Line ${pos}`;
      const list = el("ul", {}, ...files.map((d, i) => el("li", { textContent: `File ${i + 1}: ${d.used} of ${d.max_uses} used, until ${when(d.until)}` })));
      const row = el("div", { className: "row" }, el("strong", { textContent: name }));
      if (isOwner()) {
        const b = button("Reset downloads", () => step(o, "downloads/reset", { pos }, "Downloads reset."));
        b.setAttribute("aria-label", `Reset downloads: ${name}`);
        row.append(b);
      }
      box.append(row, list);
    }
    return box;
  }

  // shippedText is the shipped quantity of a line and the parcels it left in.
  function shippedText(l, parcels = []) {
    const nums = [];
    parcels.forEach((f, i) => { if ((f.lines || []).some((x) => x.pos === l.pos)) nums.push(i + 1); });
    const n = l.shipped || 0;
    return nums.length ? `${n} (${nums.map((i) => `parcel ${i}`).join(", ")})` : String(n);
  }

  // actorText names who did a step: the viewer, another staff member, or a system actor.
  function actorText(actor) {
    if (actor === "stripe") return "Stripe";
    if (actor === "buyer") return "buyer";
    if (!actor || actor === "system") return "";
    return state.status && actor === state.status.user_id ? "you" : "a team member";
  }

  // eventText words an event. The server stores amounts in minor units, the
  // parcel's global id and the raw status code; the owner reads the shop
  // currency, the parcel's number within this order and the status label.
  function eventText(e, o) {
    if (e.kind === "note") return `Note: "${e.text}"`;
    if (e.kind === "mail") return `Email sent: ${e.text}`;
    let m = /^paid (\d+)$/.exec(e.text);
    if (e.kind === "payment" && m) return `Payment of ${money(Number(m[1]), o.currency)} received`;
    m = /^refunded (\d+)( in the Stripe dashboard)?$/.exec(e.text);
    if (e.kind === "refund" && m) return `Refund of ${money(Number(m[1]), o.currency)} made${m[2] || ""}`;
    m = /^\w+ parcel (\d+)$/.exec(e.text);
    if (e.kind === "status" && m) {
      const i = (o.fulfilments || []).findIndex((f) => String(f.id) === m[1]);
      return i >= 0 ? `Parcel ${i + 1} shipped` : "Parcel shipped";
    }
    if (e.kind === "status" && STATUS[e.text]) return `Order ${statusText(e.text)}`;
    return e.text;
  }

  function timeline(o) {
    const list = el("ul", { className: "timeline" });
    for (const e of o.events || []) {
      const by = actorText(e.actor);
      list.append(el("li", {}, el("span", { className: "muted", textContent: when(e.at) }), ` ${eventText(e, o)}${by ? ` by ${by}` : ""}`));
    }
    return el("div", {}, el("h3", { textContent: "Timeline" }), (o.events || []).length ? list : p("Nothing yet.", "muted"));
  }

  function noteForm(o) {
    const text = el("textarea", { rows: 3, maxLength: 1000 });
    const add = button("Add note", async () => {
      const t = text.value.trim();
      if (!t) { say("Write the note first.", true); return; }
      await step(o, "note", { text: t }, "Note added.");
      text.value = "";
    });
    return el("div", { className: "panel-box" }, el("div", {}, labelled("Add a staff note (not shown to the buyer)", text)), add);
  }

  function tagsEditor(o) {
    const chips = el("div", { className: "chips" }, ...(o.tags || []).map((t) => el("span", { className: "chip", textContent: t })));
    const input = el("input", { type: "text", className: "wide", value: (o.tags || []).join(", ") });
    const save = button("Save tags", () => step(o, "tags", { tags: input.value.split(",").map((t) => t.trim()).filter(Boolean) }, "Tags saved."));
    return el("div", {}, el("h3", { textContent: "Tags" }), chips, el("div", { className: "row" }, labelled("Tags (comma separated, up to 10)", input), save));
  }

  // step posts a fulfilment step and shows the order again.
  async function step(o, path, body, done) {
    const res = await run(() => api("POST", `/admin/orders/${o.id}/${path}`, body));
    if (!res) return;
    await detail(o.id);
    say(done);
  }

  function actions(o, extra, shipQty) {
    const row = el("div", { className: "row" });
    const open_ = o.status === "paid" || o.status === "paid_short";
    if (shipQty.length) {
      const url = el("input", { type: "text", className: "wide", maxLength: 500, placeholder: "https://" });
      row.append(labelled("Tracking URL (https)", url), button("Mark shipped", () => {
        const lines = [];
        for (const [pos, q, left] of shipQty) {
          const n = Number(q.value);
          if (!Number.isInteger(n) || n < 0 || n > left) { say("Ship a whole number of items, no more than are left.", true); return; }
          if (n > 0) lines.push({ pos, qty: n });
        }
        if (!lines.length) { say("Choose at least one item to ship.", true); return; }
        return step(o, "ship", { tracking_url: url.value.trim(), lines }, "Marked shipped.");
      }, { className: "primary" }));
    }
    if (o.status === "partly_shipped" && o.method === "delivery") {
      row.append(button("Nothing more to send", () => step(o, "ship", { finish: true }, "Marked shipped.")));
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

  // partNet is cartmath.PartNet: the net amount of k of qty units of a line, in whole minor units.
  function partNet(gross, discount, qty, k) {
    const net = Math.max(gross - discount, 0);
    if (qty <= 0 || k <= 0) return 0;
    if (k >= qty) return net;
    return Math.floor(net * k / qty);
  }

  // remaining is what a refund can still give back: what Stripe holds, then what the gift card part holds.
  function remaining(o) {
    const stripe = o.stripe_refundable ?? Math.max(0, (o.paid_amount || 0) - (o.refunded_amount || 0));
    return stripe + (o.card_refundable || 0);
  }

  // refundForm asks for the amount (all by default) and which units go back to stock.
  function refundForm(o, extra) {
    const rest = remaining(o);
    const kind = select([["full", "Full (what is left)"], ["part", "Part"]], "full");
    const amount = el("input", { type: "text", className: "money", value: plainMoney(rest, o.currency), disabled: true });
    // A part refund can name the units: the amount box then holds their net price, still editable.
    const units = [];
    const unitBox = el("div", { hidden: true });
    for (const l of o.lines || []) {
      if (l.qty <= 0) continue;
      const u = el("input", { type: "number", min: 0, max: l.qty, step: 1, value: "0" });
      units.push([l, u]);
      unitBox.append(labelled(`${l.name}${l.variant_label ? `, ${l.variant_label}` : ""}: refund units`, u), " ");
    }
    kind.addEventListener("change", () => {
      amount.disabled = kind.value === "full";
      unitBox.hidden = kind.value === "full";
      if (kind.value === "full") amount.value = plainMoney(rest, o.currency);
    });
    const back = el("input", { type: "checkbox" });
    const qtys = [];
    const restockOf = new Map();
    const list = el("div", { hidden: true });
    for (const l of o.lines || []) {
      const max = l.qty - (l.restocked || 0);
      if (!l.tracked || max <= 0) continue;
      const q = el("input", { type: "number", min: 0, max, step: 1, value: String(max) });
      qtys.push([l.pos, q, max]);
      restockOf.set(l.pos, [q, max]);
      list.append(labelled(`${l.name}${l.variant_label ? `, ${l.variant_label}` : ""}: put back`, q), " ");
    }
    back.addEventListener("change", () => { list.hidden = !back.checked; });
    for (const [l, u] of units) {
      u.addEventListener("input", () => {
        let sum = 0;
        for (const [x, ux] of units) {
          const k = Math.min(Math.max(Number(ux.value) || 0, 0), x.qty);
          sum += partNet((x.unit_amount || 0) * x.qty, x.discount || 0, x.qty, k);
        }
        amount.value = plainMoney(Math.min(sum, rest), o.currency);
        const r = restockOf.get(l.pos);
        if (r) r[0].value = String(Math.min(Math.max(Number(u.value) || 0, 0), r[1]));
      });
    }
    const form = el("div", { className: "panel-box" }, p(`Left to refund: ${money(rest, o.currency)}`),
      labelled("Refund", kind), " ", labelled("Amount", amount), unitBox);
    if (o.card_refundable > 0) form.append(p("Stripe first, the rest back to the gift card.", "muted"));
    const takeBack = [];
    for (const c of o.sold_cards || []) {
      if (!c.untouched || c.disabled) continue;
      const tick = el("input", { type: "checkbox" });
      takeBack.push([c.id, tick]);
      form.append(el("div", {}, labelled(`Take back gift card ${c.last4 ? `••••${c.last4}` : "(not sent yet)"}`, tick)));
    }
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
      const body = { amount: minor, restock };
      const cards = takeBack.filter(([, tick]) => tick.checked).map(([id]) => id);
      if (cards.length) body.cards = cards;
      await step(o, "refund", body, "Refunded.");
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
    show(controls, ...slipParts(s));
  }

  // slipParts is the body of one slip: heading, address, lines, totals, note.
  function slipParts(s) {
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
    const out = [...head, el("table", {}, tbody)];
    if (s.totals) {
      const t = s.totals;
      const off = t.discount > 0 ? `, discount -${money(t.discount, t.currency)}` : "";
      out.push(p(`Items ${money(t.items, t.currency)}${off}, delivery ${money(t.shipping, t.currency)}, total ${money(t.total, t.currency)}`));
    }
    if (s.note) out.push(p(`Note: ${s.note}`));
    return out;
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
