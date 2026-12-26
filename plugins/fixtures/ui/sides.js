// Sides tab: the sides of a season, with the private manager contact and the
// optional link to a team entry. app.js mounts it with the shared helpers.
// Manager emails are shown in the form only, never in the table.

// ---- Pure helpers (also run by node)

// sideRow is the text of one table row. It never carries the manager email.
function sideRow(side, divisionNames = {}) {
  return {
    name: side.name,
    division: divisionNames[side.division_id] || "-",
    ours: side.team ? side.team.name : "-",
    venue: side.venue ? side.venue.name : "-",
    manager: side.manager_name || "-",
  };
}

// ---- The tab

function mountSides(panel, fx) {
  const { api, el, say, run, button, confirmButton, labelled, th, p, select, state } = fx;
  const body = el("div");
  panel.append(body);

  async function load() {
    const [sides, comps] = await Promise.all([
      run(() => api("GET", "/admin/sides", null, { season: state.season })),
      run(() => api("GET", "/admin/competitions", null, { season: state.season })),
    ]);
    if (!sides || !comps) return;
    const divisions = [];
    for (const c of comps.competitions || []) for (const d of c.divisions) divisions.push({ id: d.id, name: `${c.name} · ${d.name}` });
    render(sides, divisions);
  }

  function render(data, divisions) {
    body.replaceChildren();
    const names = Object.fromEntries(divisions.map((d) => [d.id, d.name]));
    const slot = el("div");
    body.append(el("div", { className: "fx-row" }, button("Add side", () => openForm(slot, null, data, divisions))), slot);
    const tbody = el("tbody");
    for (const s of data.sides || []) {
      const r = sideRow(s, names);
      const tr = el("tr", { className: "fx-clickable" },
        ...[r.name, r.division, r.ours, r.venue, r.manager].map((t) => el("td", { textContent: t })));
      tr.addEventListener("click", () => openForm(slot, s, data, divisions));
      tbody.append(tr);
    }
    if (!(data.sides || []).length) tbody.append(el("tr", {}, el("td", { colSpan: 5, className: "fx-muted", textContent: "No sides yet." })));
    body.append(el("div", { className: "fx-scroll" },
      el("table", {}, el("thead", {}, el("tr", {}, th("Name"), th("Division"), th("Ours"), th("Venue"), th("Manager"))), tbody)));
  }

  function openForm(slot, s, data, divisions) {
    const name = el("input", { type: "text", maxLength: 80, value: s ? s.name : "" });
    const div = select([[0, "None"], ...divisions.map((d) => [d.id, d.name])], s ? s.division_id || 0 : 0);
    const team = select([["", "Opponent (no team entry)"], ...(data.teams || []).map((t) => [t.id, t.name])], s && s.team ? s.team.id : "");
    const venue = select([["", "No default venue"], ...(data.venues || []).map((v) => [v.id, v.name])], s && s.venue ? s.venue.id : "");
    const mname = el("input", { type: "text", maxLength: 120, value: s ? s.manager_name : "" });
    const memail = el("input", { type: "email", maxLength: 254, value: s ? s.manager_email : "" });
    const fields = el("div", { className: "fx-fields" });
    for (const [label, control] of [["Name", name], ["Division", div], ["Our team", team], ["Default venue", venue],
      ["Manager name", mname], ["Manager email", memail]]) {
      fields.append(el("span", { textContent: label }), control);
    }
    const actions = el("div", { className: "fx-row" });
    actions.append(button("Save", async () => {
      const out = await run(() => api("POST", "/admin/sides", {
        id: s ? s.id : 0, season_id: state.season, division_id: Number(div.value), name: name.value,
        team_id: team.value, venue_id: venue.value, manager_name: mname.value, manager_email: memail.value,
      }));
      if (!out) return;
      say("Side saved.");
      await load();
    }, { className: "fx-primary" }), button("Clear contact", () => { mname.value = ""; memail.value = ""; }), button("Cancel", () => slot.replaceChildren()));
    if (s && fx.isOwner()) {
      actions.append(confirmButton("Delete", "Click again to delete", "Deleting removes the manager contact too.", async () => {
        const out = await run(() => api("POST", `/admin/sides/${s.id}/delete`, {}));
        if (!out) return;
        say("Side deleted.");
        await load();
      }));
    }
    slot.replaceChildren(el("div", { className: "fx-box" }, fields, p("Private: never shown on the site.", "fx-muted"), actions));
    name.focus();
  }

  return load();
}

if (typeof globalThis !== "undefined") globalThis.FX_TABS = Object.assign(globalThis.FX_TABS || {}, { sides: mountSides });

if (typeof module !== "undefined") {
  module.exports = { sideRow };
}
