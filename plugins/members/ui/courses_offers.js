// Offers and Orders views of the Courses tab (owner only): what is for sale
// and what was bought. Loaded before courses.js, which calls drawOffers and
// drawOrders with the page's helpers. Text is set with textContent or value,
// never as markup.
(function (root) {
  const STR = {
    offers: "Offers", orders: "Orders", noKeys: "Add your Stripe keys in Settings: paid courses show 'Enrolment opens soon' until then.",
    title: "Title", kind: "Kind", courses: "Courses", price: "Price", status: "Status", course: "Course", bundle: "Bundle",
    free: "Free", open: "Open", closed: "Closed", notSynced: "Not synced", noOffers: "No offers yet.",
    edit: "Edit", sync: "Sync", openOffer: "Open", closeOffer: "Close", newOffer: "New offer", editOffer: "Edit offer",
    amount: "Price (0 = Free, courses only)", currency: "Currency", offerOpen: "Open for enrolment", save: "Save", cancel: "Cancel",
    saved: "Offer saved.", checkKey: "Check key", keyOk: (mode) => `Key OK (${mode || "test"} mode)`,
    missingScope: (names) => `Missing scope: ${names.join(", ")}`,
    keyNone: "Add your Stripe keys in Settings first.", keyRefused: "Stripe refused the key.", keyDown: "Stripe could not be reached.",
    syncedOk: "Offer synced with Stripe.", syncNotConfigured: "Stripe is not set up, so nothing was synced.",
    syncAgain: "Partly synced, press Sync again.", syncRefused: "Stripe refused the change.", syncDown: "Stripe could not be reached. Press Sync again.",
    date: "Date", email: "Email", offer: "Offer", paid: "Paid", tax: "Tax", refund: "Refund", refundArmed: "Confirm refund",
    refundHint: "Press again to refund the full amount and end the buyer's access.", refunded: "Order refunded.",
    refundRefused: "Stripe refused the refund.", refundDown: "Stripe could not be reached. Try again.", noOrders: "No orders yet.",
    stOpen: "Open", stHeld: "Waiting for the buyer to sign in", stPaid: "Paid", stExpired: "Expired", stRefunded: "Refunded", stWithdrawn: "Withdrawn",
  };

  // priceLabel is "EUR 89.00", or "Free" for a zero amount.
  function priceLabel(amount, currency) {
    const a = String(amount == null ? "" : amount);
    if (a === "" || Number(a) === 0) return STR.free;
    return `${currency || ""} ${a}`.trim();
  }

  // offerStatus is what the Status column shows for an offer.
  function offerStatus(o) {
    const parts = [o.open ? STR.open : STR.closed];
    if (!o.free && !o.synced) parts.push(STR.notSynced);
    return parts.join(", ");
  }

  function orderStatusLabel(s) {
    return {
      open: STR.stOpen, held: STR.stHeld, paid: STR.stPaid, expired: STR.stExpired, refunded: STR.stRefunded, withdrawn: STR.stWithdrawn,
    }[s] || String(s || "");
  }

  // missingLine is the answer of Check key: the key's mode, or the scopes it lacks.
  function missingLine(res) {
    const r = res || {};
    if (!r.ok) return { not_configured: STR.keyNone, refused: STR.keyRefused }[r.reason] || STR.keyDown;
    if (Array.isArray(r.missing) && r.missing.length) return STR.missingScope(r.missing);
    return STR.keyOk(r.mode);
  }

  // syncLine says what a save or sync did, from the server's result.
  function syncLine(sync) {
    const s = sync || {};
    if (s.synced) return STR.syncedOk;
    return { not_configured: STR.syncNotConfigured, again: STR.syncAgain, refused: STR.syncRefused, down: STR.syncDown }[s.reason] || STR.syncDown;
  }

  // orderPaid is the amount the buyer paid: the total when known.
  function orderPaid(o) {
    return `${o.currency || ""} ${o.amount_total || o.amount || ""}`.trim();
  }

  const helpers = { priceLabel, offerStatus, orderStatusLabel, missingLine, syncLine, orderPaid, STR };

  function drawOffers(panel, ctx) {
    const { api, el, say, run } = ctx;
    const state = { stripe: null, offers: [], courses: [], editing: null, kind: "course" };
    const button = (text, onClick, props = {}) => {
      const b = el("button", { type: "button", textContent: text, ...props });
      b.addEventListener("click", onClick);
      return b;
    };
    let fieldSeq = 0;
    const field = (text, control) => {
      fieldSeq += 1;
      control.id = `hm-ofr-f${fieldSeq}`;
      return [el("label", { textContent: text, htmlFor: control.id }), control];
    };

    async function load() {
      const data = await run(() => api("GET", "/admin/courses/offers"));
      if (!data) return;
      state.stripe = data.stripe;
      state.offers = data.offers || [];
      state.courses = data.courses || [];
      draw();
    }

    async function save(body) {
      const data = await run(() => api("POST", "/admin/courses/offers", body));
      if (!data) return false;
      const sync = data.sync || {};
      say(`${STR.saved} ${syncLine(sync)}`, Boolean(sync.reason) && sync.reason !== "not_configured");
      state.editing = null;
      await load();
      return true;
    }

    async function doSync(o) {
      const data = await run(() => api("POST", `/admin/courses/offers/${o.id}/sync`, {}));
      if (!data) return;
      say(syncLine(data.sync), !(data.sync && data.sync.synced));
      await load();
    }

    function offerRow(o) {
      const actions = el("td", { className: "actions" },
        button(STR.edit, () => { state.editing = o; state.kind = o.kind; draw(); }));
      if (!o.free && !o.synced) actions.append(button(STR.sync, () => doSync(o)));
      actions.append(button(o.open ? STR.closeOffer : STR.openOffer, () => save({
        id: o.id, kind: o.kind, courses: o.courses, title: o.title, amount: o.amount, currency: o.currency, open: !o.open,
      })));
      return el("tr", {}, el("td", { textContent: o.title }), el("td", { textContent: o.kind === "bundle" ? STR.bundle : STR.course }),
        el("td", { textContent: (o.course_titles || []).join(", ") }), el("td", { textContent: priceLabel(o.amount, o.currency) }),
        el("td", { textContent: offerStatus(o) }), actions);
    }

    function form() {
      const edit = state.editing;
      const kind = el("select", {}, el("option", { value: "course", textContent: STR.course }), el("option", { value: "bundle", textContent: STR.bundle }));
      kind.value = edit ? edit.kind : state.kind;
      kind.disabled = Boolean(edit);
      const one = el("select", {});
      for (const c of state.courses) one.append(el("option", { value: String(c.id), textContent: c.title }));
      const boxes = state.courses.map((c) => ({ c, box: el("input", { type: "checkbox", checked: false, value: String(c.id) }) }));
      const many = el("div", {}, ...boxes.map(({ c, box }) => el("label", {}, box, ` ${c.title}`)));
      const showKind = () => { one.hidden = kind.value === "bundle"; many.hidden = kind.value !== "bundle"; };
      kind.addEventListener("change", () => { state.kind = kind.value; showKind(); });
      showKind();
      const title = el("input", { type: "text", className: "wide", maxLength: 120, value: edit ? edit.title : "" });
      const amount = el("input", { type: "text", value: edit ? edit.amount : "" });
      const currency = el("input", { type: "text", maxLength: 3, value: edit ? edit.currency : "EUR" });
      const open = el("input", { type: "checkbox", checked: edit ? Boolean(edit.open) : true });
      const submit = async () => {
        const k = edit ? edit.kind : kind.value;
        const body = { kind: k, title: title.value.trim(), amount: amount.value.trim(), currency: currency.value.trim().toUpperCase(), open: open.checked };
        if (edit) {
          body.id = edit.id;
          body.courses = edit.courses;
        } else {
          body.courses = k === "bundle" ? boxes.filter((b) => b.box.checked).map((b) => Number(b.box.value)) : [Number(one.value)];
        }
        await save(body);
      };
      const buttons = el("div", { className: "row" }, button(STR.save, submit, { className: "primary" }));
      if (edit) buttons.append(button(STR.cancel, () => { state.editing = null; draw(); }));
      return el("div", { className: "panel-box" }, el("h2", { textContent: edit ? STR.editOffer : STR.newOffer }),
        el("div", { className: "fields" }, ...field(STR.kind, kind), ...field(STR.course, one), el("div", {}, many), ...field(STR.title, title),
          ...field(STR.amount, amount), ...field(STR.currency, currency), ...field(STR.offerOpen, open)), buttons);
    }

    function draw() {
      const out = ctx.header();
      if (!state.stripe || !state.stripe.ready) out.push(el("p", { className: "muted", textContent: STR.noKeys }));
      if (!state.offers.length) {
        out.push(el("p", { className: "muted", textContent: STR.noOffers }));
      } else {
        const head = el("tr", {}, ...[STR.title, STR.kind, STR.courses, STR.price, STR.status, ""].map((x) => el("th", { textContent: x })));
        out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), el("tbody", {}, ...state.offers.map(offerRow)))));
      }
      const check = button(STR.checkKey, async () => {
        check.disabled = true;
        const answer = await run(() => api("POST", "/admin/stripe/test", {}));
        check.disabled = false;
        if (answer) say(missingLine(answer), !answer.ok || Boolean(answer.missing && answer.missing.length));
      });
      out.push(el("div", { className: "row" }, check));
      out.push(form());
      panel.replaceChildren(...out);
    }

    return load();
  }

  function drawOrders(panel, ctx) {
    const { api, el, say, run, confirmButton } = ctx;

    async function load() {
      const data = await run(() => api("GET", "/admin/courses/orders"));
      if (!data) return;
      draw(data.orders || []);
    }

    async function refund(o) {
      const data = await run(() => api("POST", `/admin/courses/orders/${o.id}/refund`, {}));
      if (!data) return;
      if (data.ok) say(STR.refunded);
      else say(data.reason === "refused" ? STR.refundRefused : STR.refundDown, true);
      await load();
    }

    function draw(orders) {
      const out = ctx.header();
      if (!orders.length) {
        out.push(el("p", { className: "muted", textContent: STR.noOrders }));
      } else {
        const head = el("tr", {}, ...[STR.date, STR.email, STR.offer, STR.paid, STR.tax, STR.status, ""].map((x) => el("th", { textContent: x })));
        const body = el("tbody");
        for (const o of orders) {
          const actions = el("td", { className: "actions" });
          if (o.can_refund) actions.append(confirmButton(STR.refund, STR.refundArmed, STR.refundHint, () => refund(o)));
          body.append(el("tr", {}, el("td", { textContent: String(o.created_at || "").slice(0, 10) }), el("td", { textContent: o.email }),
            el("td", { textContent: o.title }), el("td", { textContent: orderPaid(o) }),
            el("td", { textContent: o.tax ? `${o.currency} ${o.tax}` : "" }), el("td", { textContent: orderStatusLabel(o.status) }), actions));
        }
        out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
      }
      panel.replaceChildren(...out);
    }

    return load();
  }

  root.membersCoursesOffers = { drawOffers, drawOrders, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
