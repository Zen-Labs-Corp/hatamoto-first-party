// Tiers tab (owner only): the Stripe status, the tiers with their sync state,
// and the form that creates or edits one. Loaded before app.js; it gets the
// page's api() and say() through mount(). Text is set with textContent or
// value, never as markup, and no key material is ever shown: the server only
// answers whether Stripe is ready and in which mode.
(function (root) {
  const STR = {
    stripeOn: (mode) => `Stripe: connected${mode ? `, ${mode} mode` : ""}`,
    stripeOff: "Stripe: not set up (enter the keys in the plugin settings)",
    check: "Check key", checking: "Checking...", keyOk: "Stripe accepted the key.",
    keyRefused: "Stripe refused the key.", keyDown: "Could not reach Stripe.", keyNone: "No key is saved yet.",
    tier: "Tier", monthly: "Monthly", annual: "Annual", trial: "Trial", founding: "Founding", stripe: "Stripe",
    synced: "synced", notSynced: "not synced", archived: "archived",
    sync: "Sync", edit: "Edit", archive: "Archive", newTier: "New tier", noTiers: "No tiers yet.",
    name: "Name", slug: "Slug", benefits: "Benefits (one per line)", currency: "Currency", monthlyPrice: "Monthly price",
    annualPrice: "Annual price", trialDays: "Trial days", foundingTier: "Founding tier", foundingCap: "Seats (0 = no cap)", order: "Order",
    invoiceTier: "Members may pay by invoice (needs an annual price)",
    save: "Save and sync", cancel: "Cancel", saved: "Tier saved.",
    syncedOk: "Tier synced with Stripe.", syncNotConfigured: "Saved. Stripe is not set up, so nothing was synced.",
    syncAgain: "Partly synced, press Sync again.", syncRefused: "Saved, but Stripe refused the change.", syncDown: "Saved, but Stripe could not be reached. Press Sync again.",
    waiting: (n) => `Payments waiting for a sign-in: ${n}`,
    waitingHelp: "These payers used an address that already belongs to a member and have not signed in since. Their Stripe subscription is billing. Find the customer in Stripe to refund or cancel it.",
    waitingMore: (shown, total) => `Showing the newest ${shown} of ${total}.`,
    email: "Email", status: "Status", created: "Created", customer: "Stripe customer",
    archivedOk: "Tier archived.", slugTaken: "That slug is already used.",
  };

  // stripeLabel is the header line of the tab.
  function stripeLabel(stripe) {
    return stripe && stripe.ready ? STR.stripeOn(stripe.mode) : STR.stripeOff;
  }

  // syncMessage says what a save or sync did, from the server's result.
  function syncMessage(sync, savedText) {
    const s = sync || {};
    if (s.synced) return savedText ? `${STR.saved} ${STR.syncedOk}` : STR.syncedOk;
    const why = {
      not_configured: STR.syncNotConfigured, again: STR.syncAgain, refused: STR.syncRefused, down: STR.syncDown,
    }[s.reason] || STR.syncDown;
    return why;
  }

  // keyMessage says what the key check found.
  function keyMessage(answer) {
    if (answer && answer.ok) return STR.keyOk;
    return { not_configured: STR.keyNone, refused: STR.keyRefused }[answer && answer.reason] || STR.keyDown;
  }

  // priceLabel is "EUR 9" or a dash when the interval has no price.
  function priceLabel(currency, amount) {
    return amount ? `${currency} ${amount}` : "-";
  }

  function foundingLabel(t) {
    if (!t.founding) return "-";
    return t.founding_cap ? `${t.founding_cap} seats` : "yes";
  }

  function trialLabel(days) {
    return days ? `${days} days` : "-";
  }

  // waitingLines is the claims block as plain data: a heading, and one row of
  // cells per claim (masked email, tier, status, date, Stripe customer id).
  function waitingLines(claims) {
    const c = claims || {};
    const rows = c.rows || [];
    return {
      heading: STR.waiting(c.total || 0),
      more: c.total > rows.length ? STR.waitingMore(rows.length, c.total) : "",
      rows: rows.map((r) => [r.email, r.tier, r.status, r.created, r.customer_id || "-"]),
    };
  }

  // fieldIds hands out a fresh control id for each form field, so a label can
  // point at its control with htmlFor.
  let fieldSeq = 0;
  function fieldIds(text) {
    fieldSeq += 1;
    return { id: `hm-tier-f${fieldSeq}`, text };
  }

  const helpers = { fieldIds, waitingLines, stripeLabel, syncMessage, keyMessage, priceLabel, foundingLabel, trialLabel, STR };

  if (typeof document !== "undefined") {
    const el = (tag, props = {}, ...kids) => {
      const node = Object.assign(document.createElement(tag), props);
      for (const kid of kids) node.append(kid);
      return node;
    };
    const button = (text, onClick, props = {}) => {
      const b = el("button", { type: "button", textContent: text, ...props });
      b.addEventListener("click", onClick);
      return b;
    };
    const field = (text, control) => {
      control.id = control.id || fieldIds(text).id;
      return [el("label", { textContent: text, htmlFor: control.id }), control];
    };

    // mount draws the tab into panel. api(method, path, body) and say(text,
    // isError) are the page's own.
    function mount(panel, api, say) {
      const state = { tiers: [], stripe: null, claims: null, form: null };
      const attempt = async (fn) => {
        try { return await fn(); } catch (e) { say(e.status === 409 ? STR.slugTaken : e.message, true); return undefined; }
      };

      async function load() {
        const data = await attempt(() => api("GET", "/admin/tiers"));
        if (!data) return;
        state.tiers = data.tiers || [];
        state.stripe = data.stripe;
        state.claims = data.claims;
        draw();
      }

      function header() {
        const status = el("span", { textContent: stripeLabel(state.stripe) });
        const check = button(STR.check, async () => {
          check.disabled = true;
          status.textContent = STR.checking;
          const answer = await attempt(() => api("POST", "/admin/stripe/test", {}));
          check.disabled = false;
          status.textContent = stripeLabel(state.stripe);
          if (answer) say(keyMessage(answer), !answer.ok);
        });
        return el("div", { className: "row" }, status, check);
      }

      function row(t) {
        const stripe = t.archived ? STR.archived : t.synced ? STR.synced : STR.notSynced;
        const actions = el("td", { className: "actions" });
        if (!t.archived) {
          if (!t.synced) actions.append(button(STR.sync, () => doSync(t)));
          actions.append(button(STR.edit, () => openForm(t)), button(STR.archive, () => doArchive(t)));
        }
        return el("tr", {},
          el("td", { textContent: t.name }), el("td", { textContent: priceLabel(t.currency, t.monthly) }),
          el("td", { textContent: priceLabel(t.currency, t.annual) }), el("td", { textContent: trialLabel(t.trial_days) }),
          el("td", { textContent: foundingLabel(t) }), el("td", { textContent: stripe }), actions);
      }

      async function doSync(t) {
        const data = await attempt(() => api("POST", `/admin/tiers/${t.id}/sync`, {}));
        if (!data) return;
        say(syncMessage(data.sync, false), !data.sync.synced);
        await load();
      }

      async function doArchive(t) {
        if (!(await attempt(() => api("POST", `/admin/tiers/${t.id}/archive`, {})))) return;
        say(STR.archivedOk);
        await load();
      }

      function openForm(t) {
        const editing = Boolean(t);
        const v = t || { currency: "EUR", trial_days: 0, founding_cap: 0, sort_order: state.tiers.length };
        const f = {
          name: el("input", { type: "text", className: "wide", maxLength: 80, value: v.name || "" }),
          slug: el("input", { type: "text", maxLength: 40, value: v.slug || "", disabled: editing }),
          benefits: el("textarea", { rows: 4, className: "wide", value: v.benefits || "" }),
          currency: el("input", { type: "text", size: 4, maxLength: 3, value: v.currency }),
          monthly: el("input", { type: "text", size: 8, value: v.monthly || "" }),
          annual: el("input", { type: "text", size: 8, value: v.annual || "" }),
          trial: el("input", { type: "number", min: 0, max: 730, value: String(v.trial_days || 0) }),
          founding: el("input", { type: "checkbox", checked: Boolean(v.founding) }),
          invoice: el("input", { type: "checkbox", checked: Boolean(v.invoice_allowed) }),
          cap: el("input", { type: "number", min: 0, value: String(v.founding_cap || 0) }),
          order: el("input", { type: "number", value: String(v.sort_order || 0) }),
        };
        const submit = async () => {
          const body = {
            name: f.name.value.trim(), benefits: f.benefits.value, currency: f.currency.value.trim(),
            monthly: f.monthly.value.trim(), annual: f.annual.value.trim(), trial_days: Number(f.trial.value) || 0,
            founding: f.founding.checked, founding_cap: f.founding.checked ? Number(f.cap.value) || 0 : 0,
            sort_order: Number(f.order.value) || 0, invoice_allowed: f.invoice.checked,
          };
          if (editing) body.id = t.id; else body.slug = f.slug.value.trim();
          const data = await attempt(() => api("POST", "/admin/tiers", body));
          if (!data) return;
          say(syncMessage(data.sync, true), Boolean(data.sync) && !data.sync.synced && data.sync.reason !== "not_configured");
          state.form = null;
          await load();
        };
        const fields = el("div", { className: "fields" });
        for (const [text, control] of [
          [STR.name, f.name], [STR.slug, f.slug], [STR.benefits, f.benefits], [STR.currency, f.currency], [STR.monthlyPrice, f.monthly],
          [STR.annualPrice, f.annual], [STR.invoiceTier, f.invoice], [STR.trialDays, f.trial], [STR.foundingTier, f.founding], [STR.foundingCap, f.cap], [STR.order, f.order],
        ]) fields.append(...field(text, control));
        state.form = el("div", { className: "panel-box" }, el("h2", { textContent: editing ? t.name : STR.newTier }), fields,
          el("div", { className: "row" }, button(STR.save, submit, { className: "primary" }),
            button(STR.cancel, () => { state.form = null; draw(); })));
        draw();
      }

      function waiting() {
        const w = waitingLines(state.claims);
        if (!w.rows.length) return [el("p", { className: "muted", textContent: w.heading })];
        const head = el("tr", {}, ...[STR.email, STR.tier, STR.status, STR.created, STR.customer].map((x) => el("th", { textContent: x })));
        const body = el("tbody");
        for (const cells of w.rows) body.append(el("tr", {}, ...cells.map((x) => el("td", { textContent: x }))));
        const out = [el("h2", { textContent: w.heading }), el("p", { className: "muted", textContent: STR.waitingHelp }),
          el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body))];
        if (w.more) out.push(el("p", { className: "muted", textContent: w.more }));
        return out;
      }

      function draw() {
        const out = [header()];
        if (state.tiers.length) {
          const head = el("tr", {}, ...[STR.tier, STR.monthly, STR.annual, STR.trial, STR.founding, STR.stripe, ""].map((x) => el("th", { textContent: x })));
          const body = el("tbody");
          for (const t of state.tiers) body.append(row(t));
          out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
        } else {
          out.push(el("p", { className: "muted", textContent: STR.noTiers }));
        }
        out.push(state.form || el("div", { className: "row" }, button(STR.newTier, () => openForm(null))));
        out.push(...waiting());
        panel.replaceChildren(...out);
      }

      return load();
    }
    root.membersTiers = { mount, ...helpers };
  }
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
