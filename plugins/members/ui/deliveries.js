// Deliveries tab: the runs, one run's items and the marking of them. Loaded
// before app.js; it gets the page's helpers through mount(). Text is set with
// textContent, never as markup. Item states and methods are the contract
// values: to_send, sent, to_collect, collected, hold, problem; delivery, pickup.
(function (root) {
  const STR = {
    emptyRuns: "No runs yet.", noTiers: "No tier has a delivery or a pickup yet.",
    newRun: "New run", tier: "Tier", name: "Name", date: "Date", create: "Create run",
    runs: "Runs", run: "Run", state: "State", open: "open", closed: "closed", back: "Back to the runs",
    member: "Member", shipTo: "Ship to / pickup", paidThrough: "Paid through", action: "",
    markSent: "Mark sent", sendMail: "Send mail", ready: "Send \"ready\"", collected: "Mark collected",
    sentNote: "Sent", collectedNote: "Collected", toSendNote: "To send", toCollectNote: "To collect", holdNote: "Hold (payment failed)",
    noAddress: "No address", outside: "Outside delivery area", problemNote: "Problem",
    markAllSent: "Mark all sent", tellReady: "Tell pickups it is ready", refresh: "Refresh list", close: "Close run", reopen: "Reopen run",
    packing: "Packing list", csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
    emptyItems: "No members in this run.", footer: "Marking sent mails the member; pickups get \"ready to collect\".",
    pickup: "Pickup", capped: "Showing {shown} of {total} items. Marking sent still covers all of them.",
  };

  // ---- Pure helpers (also run by node)

  function n(v) { return Number(v) || 0; }

  // countsLine is the line above the items. Problems are hold and problem items.
  function countsLine(counts) {
    const c = counts || {};
    return `To send ${n(c.to_send)} · To collect ${n(c.to_collect)} · Sent ${n(c.sent) + n(c.collected)} · Problems ${n(c.hold) + n(c.problem)}`;
  }

  // listCounts is countsLine for a row of the runs list (sent covers collected, problems hold).
  function listCounts(run) {
    return countsLine({ to_send: run.to_send, to_collect: run.to_collect, sent: run.sent, problem: run.problems });
  }

  // stateNote says what an item is when it has no button.
  function stateNote(item) {
    switch (item.state) {
      case "to_send": return STR.toSendNote;
      case "sent": return STR.sentNote;
      case "to_collect": return STR.toCollectNote;
      case "collected": return STR.collectedNote;
      case "hold": return STR.holdNote;
      case "problem": return item.reason === "no_address" ? STR.noAddress : item.reason === "outside" ? STR.outside : STR.problemNote;
      default: return "";
    }
  }

  // itemAction is {actions: [{label, op}]} for an item that can be marked, else {note}.
  // A closed run has notes only.
  function itemAction(item, closed) {
    if (closed) return { note: stateNote(item) };
    switch (item.state) {
      case "to_send": return { actions: [{ label: STR.markSent, op: "sent" }] };
      case "sent": return item.mailed ? { note: STR.sentNote } : { actions: [{ label: STR.sendMail, op: "sent" }], note: STR.sentNote };
      case "to_collect": {
        const actions = [];
        if (!item.ready_mailed) actions.push({ label: STR.ready, op: "ready" });
        actions.push({ label: STR.collected, op: "collected" });
        return { actions };
      }
      default: return { note: stateNote(item) };
    }
  }

  // shipTo is the address of a delivery item on one line, or "Pickup".
  function shipTo(item) {
    if (item.method === "pickup") return STR.pickup;
    return [item.name_to, item.line1, item.line2, item.city, item.region, item.postcode, item.country]
      .map((p) => String(p || "").trim()).filter(Boolean).join(", ");
  }

  function dateOnly(s) { return String(s || "").slice(0, 10); }

  const helpers = { countsLine, listCounts, stateNote, itemAction, shipTo, dateOnly };

  function mount(panel, deps) {
    const { api, el, say, run, copyField, csvPath } = deps;
    const path = "/admin/members";
    const query = { view: "deliveries" };
    const post = (body) => api("POST", path, body, query);
    const text = (t, className = "") => el("p", { textContent: t, className });
    const button = (label, onClick) => {
      const b = el("button", { type: "button", textContent: label });
      b.addEventListener("click", onClick);
      return b;
    };
    const table = (heads, rows) => {
      const body = el("tbody");
      for (const cells of rows) body.append(el("tr", {}, ...cells.map((c) => el("td", {}, c))));
      return el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, el("tr", {}, ...heads.map((h) => el("th", { textContent: h })))), body));
    };

    async function showList() {
      const data = await run(() => api("GET", path, null, query));
      if (!data) return;
      const tiers = data.tiers || [];
      const out = [el("h2", { textContent: STR.newRun })];
      if (!tiers.length) {
        out.push(text(STR.noTiers, "muted"));
      } else {
        const tier = el("select", { id: "run-tier" }, ...tiers.map((t) => el("option", { value: String(t.id), textContent: t.name })));
        const name = el("input", { type: "text", id: "run-name", maxLength: 80 });
        const date = el("input", { type: "date", id: "run-date" });
        const label = (t, c) => el("label", { htmlFor: c.id, textContent: t });
        const create = button(STR.create, async () => {
          if (create.disabled) return;
          create.disabled = true;
          const res = await run(() => post({ op: "create", tier: Number(tier.value), name: name.value, date: date.value }));
          if (res) showRun(res.id);
          else create.disabled = false;
        });
        out.push(el("div", { className: "row" }, label(STR.tier, tier), tier, label(STR.name, name), name, label(STR.date, date), date, create));
      }
      out.push(el("h2", { textContent: STR.runs }));
      const rows = (data.runs || []).map((r) => {
        const open = button(r.name, () => showRun(r.id));
        return [open, r.tier_name || "", dateOnly(r.date), r.state === "closed" ? STR.closed : STR.open, listCounts(r)];
      });
      const total = n((data.counts || {}).total);
      if (total > rows.length) out.push(text(STR.capped.replace("{shown}", String(rows.length)).replace("{total}", String(total)), "muted"));
      out.push(rows.length ? table([STR.run, STR.tier, STR.date, STR.state, ""], rows) : text(STR.emptyRuns, "muted"));
      panel.replaceChildren(...out);
    }

    async function showRun(id) {
      const data = await run(() => api("GET", path, null, { ...query, run: String(id) }));
      if (!data) return;
      const closed = data.run.state === "closed";
      const reload = () => showRun(id);
      const op = (body) => async () => { if (await run(() => post({ ...body, run: id }))) reload(); };
      // loop repeats a bulk op while the server says more is waiting.
      const loop = (name) => async () => {
        let done = 0;
        for (;;) {
          const res = await run(() => post({ op: name, run: id }));
          if (!res) break;
          done += n(res.done);
          say(`${done} done` + (n(res.remaining) > 0 ? `, ${n(res.remaining)} to go` : ""));
          if (!(n(res.remaining) > 0) || !n(res.done)) break;
        }
        reload();
      };

      const out = [
        el("div", { className: "row" }, button(STR.back, showList)),
        el("h2", { textContent: `${data.run.name} · ${data.run.tier_name || ""} · ${dateOnly(data.run.date)}` }),
        text(countsLine(data.counts), "headline"),
      ];
      const bar = el("div", { className: "row" });
      if (!closed) bar.append(button(STR.markAllSent, loop("sent_all")), button(STR.tellReady, loop("ready_all")), button(STR.refresh, op({ op: "refresh" })), button(STR.close, op({ op: "close" })));
      else bar.append(button(STR.reopen, op({ op: "reopen" })));
      const csv = el("span");
      bar.append(button(STR.packing, () => csv.replaceChildren(copyField(`${csvPath}&run=${id}`), el("span", { className: "muted", textContent: STR.csvHint }))), csv);
      out.push(bar);

      const rows = (data.items || []).map((it) => {
        const a = itemAction(it, closed);
        const cell = el("span", { className: "row" });
        for (const act of a.actions || []) cell.append(button(act.label, op({ op: act.op, member: it.member })));
        if (a.note) cell.append(el("span", { className: "muted", textContent: a.note }));
        return [it.name || "", shipTo(it), dateOnly(it.paid_through), cell];
      });
      out.push(rows.length ? table([STR.member, STR.shipTo, STR.paidThrough, STR.action], rows) : text(STR.emptyItems, "muted"));
      out.push(text(STR.footer, "muted"));
      panel.replaceChildren(...out);
    }

    return showList();
  }

  root.membersDeliveries = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
