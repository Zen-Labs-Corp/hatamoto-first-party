// Class booking admin page: the "Booking rules" panel of the Timetable tab.
// One row per class: whether it can be booked online, who may book it and the
// tiers it is included for. It is loaded after app.js and uses its helpers.
// Text is set with textContent or value, never as markup.

const RULE_STRINGS = {
  title: "Booking rules",
  hint: "Members-only and included rules need Sign-in mode: site.",
  loading: "Loading booking rules...",
  noClasses: "No classes yet.",
  unavailable: "The class list could not be read.",
  class: "Class", youngest: "Youngest age", oldest: "Oldest age", booking: "Booking", who: "Who may book", tiers: "Tiers", included: "Included for tiers",
  open: "Bookable", none: "No booking",
  everyone: "Everyone", members: "Signed-in members", chosen: "Chosen tiers",
  tiersHint: "Tier names, separated by commas.", save: "Save", saved: "Booking rule saved.",
};

const RULE_WHO = [["everyone", RULE_STRINGS.everyone], ["members", RULE_STRINGS.members], ["tiers", RULE_STRINGS.chosen]];

function tierList(text) {
  return String(text).split(/[\s,]+/).map((t) => t.trim().toLowerCase()).filter(Boolean);
}

// openClassRules returns the panel at once and fills it when the rules arrive.
function openClassRules() {
  const box = el("div", { className: "cb-box" }, el("h2", { textContent: RULE_STRINGS.title }), p(RULE_STRINGS.hint, "cb-hint"), p(RULE_STRINGS.loading, "cb-muted"));
  run(async () => {
    const out = await api("GET", "/admin/class-rules");
    renderClassRules(box, out);
  });
  return box;
}

function renderClassRules(box, out) {
  const byClass = new Map((out.rules || []).map((r) => [r.class_id, r]));
  const head = [el("h2", { textContent: RULE_STRINGS.title }), p(RULE_STRINGS.hint, "cb-hint")];
  if (out.classes_unavailable) head.push(p(RULE_STRINGS.unavailable, "cb-notice cb-error"));
  const rows = (out.classes || []).map((c) => classRuleRow(c, byClass.get(c.id)));
  const table = rows.length
    ? el("table", {}, el("thead", {}, el("tr", {},
      ...[RULE_STRINGS.class, RULE_STRINGS.booking, RULE_STRINGS.who, RULE_STRINGS.tiers, RULE_STRINGS.included, RULE_STRINGS.youngest, RULE_STRINGS.oldest].map((t) => el("th", { textContent: t })), el("th"))),
      el("tbody", {}, ...rows))
    : p(RULE_STRINGS.noClasses, "cb-muted");
  box.replaceChildren(...head, table);
}

function classRuleRow(c, r) {
  const rule = r || { booking: "open", who: "everyone", tiers: [], included_tiers: [] };
  const booking = select([["open", RULE_STRINGS.open], ["none", RULE_STRINGS.none]], rule.booking);
  const who = select(RULE_WHO, rule.who);
  const tiers = el("input", { type: "text", maxLength: 400, value: rule.tiers.join(", "), title: RULE_STRINGS.tiersHint });
  const included = el("input", { type: "text", maxLength: 400, value: rule.included_tiers.join(", "), title: RULE_STRINGS.tiersHint });
  const age = (v, title) => el("input", { type: "number", min: 0, max: 120, step: 1, value: v == null ? "" : v, title });
  const minAge = age(rule.min_age, RULE_STRINGS.youngest);
  const maxAge = age(rule.max_age, RULE_STRINGS.oldest);
  const sync = () => { tiers.disabled = who.value !== "tiers"; };
  who.addEventListener("change", sync);
  sync();
  return el("tr", {},
    el("td", { textContent: c.name || c.id }),
    el("td", {}, booking), el("td", {}, who), el("td", {}, tiers), el("td", {}, included), el("td", {}, minAge), el("td", {}, maxAge),
    el("td", { className: "cb-actions" }, button(RULE_STRINGS.save, () => run(async () => {
      await api("POST", "/admin/class-rules", {
        class_id: c.id, booking: booking.value, who: who.value,
        tiers: who.value === "tiers" ? tierList(tiers.value) : [], included_tiers: tierList(included.value),
        min_age: minAge.value === "" ? null : Number(minAge.value), max_age: maxAge.value === "" ? null : Number(maxAge.value),
      });
      say(RULE_STRINGS.saved);
    }), { className: "cb-primary" })));
}
