// Directory tab: the listings waiting for the office, the listed ones, the
// hidden ones and (owner only) the read-only Fields view. Loaded before
// app.js; it gets the page's helpers through mount(). Text is set with
// textContent or value, never as markup. The routes are the Members routes
// with a view or an action: GET /admin/members?view=directory and
// POST /admin/members {action}.
(function (root) {
  const STR = {
    waiting: "Waiting", listed: "Listed", hidden: "Hidden", fields: "Fields",
    newListing: "New listing", changed: "Changed", declined: "Declined",
    member: "Member", status: "Status", since: "Member since", updated: "Updated", actions: "",
    approve: "Approve", decline: "Decline", declineArmed: "Click again to decline", declineHint: "The member is not told.",
    hide: "Hide", hideArmed: "Click again to hide", hideHint: "The listing leaves the directory until you unhide it.",
    unhide: "Unhide", seen: "Mark seen", save: "Save",
    none: { waiting: "Nothing is waiting.", listed: "No listings yet.", hidden: "Nothing is hidden." },
    approved: "Listing approved.", done: "Done.", sinceSaved: "Member since saved.", badYear: "Enter a year between 1800 and 2200.",
    field: "Field", kind: "Kind", shownTo: "Shown to", filter: "Filter", public: "Everyone", membersOnly: "Members", yes: "yes",
    problems: "Problems", suggested: "Suggested set",
    fieldsHelp: "Fields are edited in the site Settings (directory fields). This view shows what the plugin uses.",
    suggestedHelp: "Copy this into the directory fields setting to start from it:",
    noFields: "No fields are set up yet.",
  };

  // ---- Pure helpers (also run by node)

  // rowLabel says why a listing is in front of the office.
  function rowLabel(row) {
    if (row.state === "pending") return STR.newListing;
    if (row.state === "declined") return STR.declined;
    return row.changed ? STR.changed : "";
  }

  // viewLabel is a sub-view name with the waiting count on the first.
  function viewLabel(view, waiting) {
    return view === "waiting" && waiting ? `${STR.waiting} (${waiting})` : STR[view];
  }

  // actionsFor lists the buttons of a row; Approve and Decline only on a new listing.
  function actionsFor(row) {
    if (row.state === "pending") return ["approve", "decline"];
    if (row.state === "listed") return row.changed ? ["seen", "hide"] : ["hide"];
    if (row.state === "hidden") return ["unhide"];
    return [];
  }

  function shownTo(field) { return field.visibility === "members" ? STR.membersOnly : STR.public; }

  const helpers = { rowLabel, viewLabel, actionsFor, shownTo, STR };

  if (typeof document !== "undefined") {
    function mount(panel, deps) {
      const { api, el, say, run, confirmButton, owner } = deps;
      const views = owner ? ["waiting", "listed", "hidden", "fields"] : ["waiting", "listed", "hidden"];
      const st = { view: "waiting", waiting: 0 };

      const act = (body, ok) => async () => {
        const res = await run(() => api("POST", "/admin/members", body));
        if (!res) return;
        say(ok);
        await load();
      };
      const btn = (text, fn) => el("button", { type: "button", textContent: text, onclick: fn });

      function rowButtons(row) {
        return actionsFor(row).map((a) => {
          const body = { action: a, member_id: row.member_id };
          if (a === "approve") return btn(STR.approve, act(body, STR.approved));
          if (a === "decline") return confirmButton(STR.decline, STR.declineArmed, STR.declineHint, act(body, STR.done));
          if (a === "hide") return confirmButton(STR.hide, STR.hideArmed, STR.hideHint, act(body, STR.done));
          if (a === "unhide") return btn(STR.unhide, act(body, STR.done));
          return btn(STR.seen, act(body, STR.done));
        });
      }

      function sinceCell(row) {
        if (row.state !== "listed" && row.state !== "hidden") return el("td", { textContent: row.since || "-" });
        const input = el("input", { type: "number", min: 1800, max: 2200, value: row.since || "", className: "year" });
        input.setAttribute("aria-label", `${STR.since}: ${row.name}`);
        const save = btn(STR.save, async () => {
          const year = Number(input.value);
          if (!Number.isInteger(year) || year < 1800 || year > 2200) { say(STR.badYear, true); return; }
          await act({ action: "since", member_id: row.member_id, year }, STR.sinceSaved)();
        });
        return el("td", {}, input, " ", save);
      }

      function table(rows) {
        const head = el("tr", {}, ...[STR.member, STR.status, STR.since, STR.updated, STR.actions].map((x) => el("th", { textContent: x })));
        const body = el("tbody");
        for (const row of rows) {
          const who = el("td", {}, el("strong", { textContent: row.name }), el("br"), el("span", { className: "muted", textContent: row.email }));
          const updated = row.updated ? String(row.updated).slice(0, 10) : "-";
          body.append(el("tr", {}, who, el("td", { textContent: rowLabel(row) || row.state }), sinceCell(row),
            el("td", { textContent: updated }), el("td", {}, ...rowButtons(row))));
        }
        return el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body));
      }

      function fieldsTable(data) {
        const out = [el("p", { className: "muted", textContent: STR.fieldsHelp })];
        const fields = data.fields || [];
        if (fields.length) {
          const head = el("tr", {}, ...[STR.field, STR.kind, STR.shownTo, STR.filter].map((x) => el("th", { textContent: x })));
          const body = el("tbody");
          for (const f of fields) {
            body.append(el("tr", {}, el("td", { textContent: `${f.label} (${f.key})` }), el("td", { textContent: f.kind }),
              el("td", { textContent: shownTo(f) }), el("td", { textContent: f.filter ? STR.yes : "" })));
          }
          out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
        } else {
          out.push(el("p", { className: "muted", textContent: STR.noFields }));
        }
        if ((data.problems || []).length) {
          out.push(el("h2", { textContent: STR.problems }), el("ul", {}, ...data.problems.map((p) => el("li", { textContent: p }))));
        }
        out.push(el("h2", { textContent: STR.suggested }), el("p", { className: "muted", textContent: STR.suggestedHelp }),
          el("pre", { textContent: JSON.stringify(data.suggested || [], null, 2) }));
        return out;
      }

      function nav() {
        return el("div", { className: "row" }, ...views.map((v) => {
          const b = btn(viewLabel(v, st.waiting), () => { st.view = v; load(); });
          b.classList.toggle("active", v === st.view);
          return b;
        }));
      }

      async function load() {
        if (st.view === "fields") {
          const data = await run(() => api("GET", "/admin/members", null, { view: "directory_fields" }));
          if (data) panel.replaceChildren(nav(), ...fieldsTable(data));
          return;
        }
        const data = await run(() => api("GET", "/admin/members", null, { view: "directory", state: st.view }));
        if (!data) return;
        st.waiting = data.waiting || 0;
        const rows = data.rows || [];
        panel.replaceChildren(nav(), rows.length ? table(rows) : el("p", { className: "muted", textContent: STR.none[st.view] }));
      }

      return load();
    }
    root.membersDirectory = { mount, ...helpers };
  }
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
