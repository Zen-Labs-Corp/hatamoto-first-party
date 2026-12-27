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
    tier: "Tier", monthly: "Monthly", quarterly: "Every 3 months", annual: "Annual", trial: "Trial", founding: "Founding", stripe: "Stripe",
    synced: "synced", notSynced: "not synced", archived: "archived",
    sync: "Sync", edit: "Edit", archive: "Archive", newTier: "New tier", noTiers: "No tiers yet.",
    name: "Name", slug: "Slug", benefits: "Benefits (one per line)", currency: "Currency", monthlyPrice: "Monthly price",
    annualPrice: "Annual price", trialDays: "Trial days", foundingTier: "Founding tier", foundingCap: "Seats (0 = no cap)", order: "Order",
    quarterlyPrice: "Price every 3 months", includesDelivery: "Includes a delivery", pickupAllowed: "Pickup available",
    deliveryCountries: "Delivery countries (codes such as GB, IE)",
    pickupText: "Pickup details (shown with the pickup choice and in the ready to collect mail)",
    perksText: "Perks (shown on the account page to members of this tier)",
    perksCode: "Perks code (a promotion code you created in Stripe)",
    confirmText: "Statement members tick before paying",
    renewsOn: "Renews on", renewsDay: "Renewal day (1 to 28)", renewsHint: "Empty: from the join date, as today.",
    pricing: "Priced", pricingSingle: "One person", pricingPerson: "Per person", pricingFamily: "One family price",
    maxAdults: "Adults at most (family price only)", minAge: "Age from (on the season cut-off date)", maxAge: "Age to",
    instalmentsEnd: "Monthly instalments end at the renewal date",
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

  // parseCountries turns "gb, ie  fr" into ["GB", "IE", "FR"]: split on commas
  // and spaces, upper-cased, empty parts dropped. The server checks the codes.
  function parseCountries(text) {
    return String(text || "").split(/[\s,;]+/).map((c) => c.trim().toUpperCase()).filter(Boolean);
  }

  const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

  // optInt is a whole number from an input, null when empty or not a number.
  function optInt(text) {
    const s = String(text === undefined || text === null ? "" : text).trim();
    return s !== "" && Number.isInteger(Number(s)) ? Number(s) : null;
  }

  // tierBody is the save body from the typed form values (all strings or booleans).
  function tierBody(v) {
    return {
      name: v.name.trim(), benefits: v.benefits, currency: v.currency.trim(),
      monthly: v.monthly.trim(), quarterly_amount: v.quarterly.trim(), annual: v.annual.trim(), trial_days: Number(v.trial) || 0,
      founding: v.founding, founding_cap: v.founding ? Number(v.cap) || 0 : 0,
      sort_order: Number(v.order) || 0, invoice_allowed: v.invoice,
      includes_delivery: v.includesDelivery, pickup_allowed: v.pickupAllowed, delivery_countries: parseCountries(v.countries),
      pickup_text: v.pickupText, perks_text: v.perksText, perks_code: v.perksCode.trim(), confirm_text: v.confirmText,
      renews_month: Number(v.renewsMonth) || 0, renews_day: Number(v.renewsDay) || 0, instalments_end_at_renewal: Boolean(v.instalments),
      pricing: v.pricing || "single", max_adults: optInt(v.maxAdults), min_age: optInt(v.minAge), max_age: optInt(v.maxAge),
    };
  }

  const helpers = { optInt, fieldIds, parseCountries, tierBody, waitingLines, stripeLabel, syncMessage, keyMessage, priceLabel, foundingLabel, trialLabel, STR };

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
          el("td", { textContent: t.name }), el("td", { textContent: priceLabel(t.currency, t.monthly) }), el("td", { textContent: priceLabel(t.currency, t.quarterly_amount) }),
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
          quarterly: el("input", { type: "text", size: 8, value: v.quarterly_amount || "" }),
          annual: el("input", { type: "text", size: 8, value: v.annual || "" }),
          includesDelivery: el("input", { type: "checkbox", checked: Boolean(v.includes_delivery) }),
          pickupAllowed: el("input", { type: "checkbox", checked: Boolean(v.pickup_allowed) }),
          countries: el("input", { type: "text", className: "wide", value: (v.delivery_countries || []).join(", ") }),
          pickupText: el("textarea", { rows: 2, className: "wide", maxLength: 500, value: v.pickup_text || "" }),
          perksText: el("textarea", { rows: 3, className: "wide", maxLength: 2000, value: v.perks_text || "" }),
          perksCode: el("input", { type: "text", maxLength: 100, value: v.perks_code || "" }),
          confirmText: el("textarea", { rows: 2, className: "wide", maxLength: 500, value: v.confirm_text || "" }),
          trial: el("input", { type: "number", min: 0, max: 730, value: String(v.trial_days || 0) }),
          renewsMonth: el("select", {}, el("option", { value: "", textContent: "" }),
            ...MONTHS.map((m, i) => el("option", { value: String(i + 1), textContent: m, selected: v.renews_month === i + 1 }))),
          renewsDay: el("input", { type: "number", min: 1, max: 28, value: v.renews_day ? String(v.renews_day) : "" }),
          instalments: el("input", { type: "checkbox", checked: Boolean(v.instalments_end_at_renewal) }),
          pricing: el("select", {}, ...[["single", STR.pricingSingle], ["person", STR.pricingPerson], ["family", STR.pricingFamily]]
            .map(([value, textContent]) => el("option", { value, textContent, selected: (v.pricing || "single") === value }))),
          maxAdults: el("input", { type: "number", min: 1, max: 20, value: v.max_adults === null || v.max_adults === undefined ? "" : String(v.max_adults) }),
          minAge: el("input", { type: "number", min: 0, max: 120, value: v.min_age === null || v.min_age === undefined ? "" : String(v.min_age) }),
          maxAge: el("input", { type: "number", min: 0, max: 120, value: v.max_age === null || v.max_age === undefined ? "" : String(v.max_age) }),
          founding: el("input", { type: "checkbox", checked: Boolean(v.founding) }),
          invoice: el("input", { type: "checkbox", checked: Boolean(v.invoice_allowed) }),
          cap: el("input", { type: "number", min: 0, value: String(v.founding_cap || 0) }),
          order: el("input", { type: "number", value: String(v.sort_order || 0) }),
        };
        const submit = async () => {
          const body = tierBody({
            name: f.name.value, benefits: f.benefits.value, currency: f.currency.value, monthly: f.monthly.value, quarterly: f.quarterly.value,
            annual: f.annual.value, trial: f.trial.value, founding: f.founding.checked, cap: f.cap.value, order: f.order.value,
            invoice: f.invoice.checked, includesDelivery: f.includesDelivery.checked, pickupAllowed: f.pickupAllowed.checked,
            countries: f.countries.value, pickupText: f.pickupText.value, perksText: f.perksText.value, perksCode: f.perksCode.value,
            confirmText: f.confirmText.value, renewsMonth: f.renewsMonth.value, renewsDay: f.renewsDay.value, instalments: f.instalments.checked,
            pricing: f.pricing.value, maxAdults: f.maxAdults.value, minAge: f.minAge.value, maxAge: f.maxAge.value,
          });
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
          [STR.quarterlyPrice, f.quarterly], [STR.annualPrice, f.annual], [STR.invoiceTier, f.invoice],
          [STR.includesDelivery, f.includesDelivery], [STR.deliveryCountries, f.countries], [STR.pickupAllowed, f.pickupAllowed], [STR.pickupText, f.pickupText],
          [STR.perksText, f.perksText], [STR.perksCode, f.perksCode], [STR.confirmText, f.confirmText], [STR.trialDays, f.trial],
          [STR.renewsOn, f.renewsMonth], [`${STR.renewsDay}. ${STR.renewsHint}`, f.renewsDay], [STR.instalmentsEnd, f.instalments],
          [STR.pricing, f.pricing], [STR.maxAdults, f.maxAdults], [STR.minAge, f.minAge], [STR.maxAge, f.maxAge],
          [STR.foundingTier, f.founding], [STR.foundingCap, f.cap], [STR.order, f.order],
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
          const head = el("tr", {}, ...[STR.tier, STR.monthly, STR.quarterly, STR.annual, STR.trial, STR.founding, STR.stripe, ""].map((x) => el("th", { textContent: x })));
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
