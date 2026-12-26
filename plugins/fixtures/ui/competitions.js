// Competitions tab: points rules, tie-breaker order and divisions. app.js
// mounts it with the shared helpers. Text is set with textContent or value.
const FX_BREAKERS = { difference: "Score difference", scored: "Scored", head_to_head: "Head to head", wins: "Wins" };
const FX_DEFAULT_BREAKERS = ["difference", "scored", "head_to_head", "wins"];
const FX_DEFAULT_POINTS = { win: 3, draw: 1, loss: 0, forfeit: 0 };

// ---- Pure helpers (also run by node)

// moveBreaker returns a copy of list with item i moved by dir (-1 up, +1 down).
function moveBreaker(list, i, dir) {
  const j = i + dir;
  const out = list.slice();
  if (i < 0 || i >= out.length || j < 0 || j >= out.length) return out;
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

// pointsValid says whether every points value is a whole number from -99 to 99.
function pointsValid(p) {
  return ["win", "draw", "loss", "forfeit"].every((k) => Number.isInteger(p[k]) && p[k] >= -99 && p[k] <= 99);
}

// ---- The tab

function mountCompetitions(panel, fx) {
  const { api, el, say, run, button, confirmButton, labelled, th, p, state } = fx;
  const body = el("div");
  panel.append(body);

  async function load() {
    const data = await run(() => api("GET", "/admin/competitions", null, { season: state.season }));
    if (!data) return;
    render(data.competitions || []);
  }

  function render(list) {
    body.replaceChildren();
    const slot = el("div");
    body.append(el("div", { className: "fx-row" }, button("Add competition", () => openForm(slot, null))), slot);
    if (!list.length) body.append(p("No competitions yet.", "fx-muted"));
    for (const c of list) body.append(card(c, slot));
  }

  function card(c, slot) {
    const pts = c.points;
    const box = el("div", { className: "fx-box" });
    const head = el("div", { className: "fx-row" },
      el("strong", { textContent: c.name }),
      el("span", { className: "fx-muted", textContent: `Win ${pts.win}, draw ${pts.draw}, loss ${pts.loss}, forfeit ${pts.forfeit}` }),
      button("Edit", () => openForm(slot, c)));
    if (fx.isOwner()) head.append(deleteButton(`/admin/competitions/${c.id}/delete`, "Competition deleted."));
    box.append(head);
    box.append(p(`Tie-breakers: ${c.tie_breakers.map((k) => FX_BREAKERS[k] || k).join(", ")}`, "fx-muted"));
    const tbody = el("tbody");
    for (const d of c.divisions) {
      const row = el("tr", {}, el("td", { textContent: d.name }), el("td", { textContent: `${d.sides} sides` }));
      const actions = el("td", { className: "fx-actions" });
      actions.append(button("Rename", () => openDivision(slot, c, d)));
      if (fx.isOwner()) actions.append(deleteButton(`/admin/divisions/${d.id}/delete`, "Division deleted."));
      row.append(actions);
      tbody.append(row);
    }
    box.append(el("table", {}, el("thead", {}, el("tr", {}, th("Division"), th("Sides"), th(""))), tbody),
      el("div", { className: "fx-row" }, button("Add division", () => openDivision(slot, c, null))));
    return box;
  }

  function deleteButton(path, done) {
    return confirmButton("Delete", "Click again to delete", "Deleting cannot be undone.", async () => {
      const out = await run(() => api("POST", path, {}));
      if (!out) return;
      say(done);
      await load();
    });
  }

  function openDivision(slot, comp, d) {
    const name = el("input", { type: "text", maxLength: 80, value: d ? d.name : "" });
    slot.replaceChildren(el("div", { className: "fx-box" },
      el("div", { className: "fx-row" }, labelled(`Division in ${comp.name}`, name),
        button("Save", async () => {
          const out = await run(() => api("POST", "/admin/divisions", d ? { id: d.id, name: name.value } : { competition_id: comp.id, name: name.value }));
          if (!out) return;
          say("Division saved.");
          await load();
        }, { className: "fx-primary" }),
        button("Cancel", () => slot.replaceChildren()))));
    name.focus();
  }

  function openForm(slot, c) {
    const pts = c ? c.points : FX_DEFAULT_POINTS;
    let breakers = c ? c.tie_breakers.slice() : FX_DEFAULT_BREAKERS.slice();
    const name = el("input", { type: "text", maxLength: 80, className: "fx-wide", value: c ? c.name : "" });
    const num = (v) => el("input", { type: "number", min: -99, max: 99, value: v });
    const win = num(pts.win), draw = num(pts.draw), loss = num(pts.loss), forfeit = num(pts.forfeit);
    const bonus = el("input", { type: "checkbox", checked: c ? c.bonus_enabled : false });
    const order = el("ol");
    const drawOrder = () => {
      order.replaceChildren();
      breakers.forEach((k, i) => {
        order.append(el("li", {}, `${FX_BREAKERS[k] || k} `,
          button("Up", () => { breakers = moveBreaker(breakers, i, -1); drawOrder(); }, { disabled: i === 0 }),
          button("Down", () => { breakers = moveBreaker(breakers, i, 1); drawOrder(); }, { disabled: i === breakers.length - 1 })));
      });
    };
    drawOrder();
    const fields = el("div", { className: "fx-fields" });
    for (const [label, control] of [["Name", name], ["Points for a win", win], ["Points for a draw", draw], ["Points for a loss", loss],
      ["Points for a forfeit", forfeit], ["Bonus points (stored only)", bonus], ["Tie-breaker order", order]]) {
      fields.append(el("span", { textContent: label }), control);
    }
    slot.replaceChildren(el("div", { className: "fx-box" }, fields, el("div", { className: "fx-row" },
      button("Save", async () => {
        const points = { win: win.valueAsNumber, draw: draw.valueAsNumber, loss: loss.valueAsNumber, forfeit: forfeit.valueAsNumber };
        if (!pointsValid(points)) { say("Points go from -99 to 99.", true); return; }
        const out = await run(() => api("POST", "/admin/competitions", {
          id: c ? c.id : 0, season_id: state.season, name: name.value, points, bonus_enabled: bonus.checked, tie_breakers: breakers,
        }));
        if (!out) return;
        say("Competition saved.");
        await load();
      }, { className: "fx-primary" }),
      button("Cancel", () => slot.replaceChildren()))));
    name.focus();
  }

  return load();
}

if (typeof globalThis !== "undefined") globalThis.FX_TABS = Object.assign(globalThis.FX_TABS || {}, { competitions: mountCompetitions });

if (typeof module !== "undefined") {
  module.exports = { moveBreaker, pointsValid };
}
