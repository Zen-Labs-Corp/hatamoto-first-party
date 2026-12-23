// Shop admin page, Gift cards tab, owner only: the cards sold and issued with
// their balance and status, the ledger of one card, and a form that issues a
// card. The list never carries a code. An issued card's code comes back once,
// in the issue answer; it is shown in a box that is emptied when the panel
// closes and kept nowhere else. Text is set with textContent or value only.
const GiftCardsTab = (() => {
  const HEADS = ["Card", "Initial", "Balance", "Source", "Sent", "Status", ""];
  const LEDGER_HEADS = ["When", "Amount", "What", "Order"];
  const REASONS = { sale: "Sold", issue: "Issued", spend: "Spent", release: "Released", refund: "Refunded" };

  const panel = () => $("#panel-giftcards");
  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };

  let cards = [];
  let more = false;
  let ledger = null; // { card, moves } of the card whose ledger is open
  let shown = ""; // the code of the card just issued, until the panel closes
  let note = "";

  const cardText = (c) => (c.last4 ? `••••${c.last4}` : "Not sent yet");

  async function load(before) {
    const res = await run(() => api("GET", "/admin/gift-cards", undefined, before ? { before: String(before) } : undefined));
    if (!res) return false;
    cards = before ? cards.concat(res.cards || []) : res.cards || [];
    more = !!res.more;
    return true;
  }

  async function open() {
    shown = "";
    ledger = null;
    note = "";
    if (await load(0)) draw();
  }

  // close forgets the code of a card just issued and empties the panel.
  function close() {
    shown = "";
    ledger = null;
    note = "";
    panel().replaceChildren();
  }

  async function showLedger(c) {
    const res = await run(() => api("GET", "/admin/gift-cards", undefined, { id: String(c.id) }));
    if (!res) return;
    ledger = { card: c, moves: res.moves || [] };
    draw();
  }

  async function disable(c) {
    try {
      await api("POST", "/admin/gift-cards", { do: "disable", id: c.id });
    } catch (e) {
      say(e.message, true);
      return;
    }
    if (await load(0)) draw();
    say("Gift card disabled.");
  }

  async function more_() {
    const last = cards[cards.length - 1];
    if (last && (await load(last.id))) draw();
  }

  function issueForm() {
    const cur = currency();
    const amount = named(el("input", { type: "text", className: "money", value: "" }), "Amount");
    const to = named(el("input", { type: "email", value: "", maxLength: 254 }), "Recipient email");
    const message = named(el("textarea", { rows: 3, value: "", maxLength: 500 }), "Message");
    const msg = el("span", { className: "stock-warn" });
    msg.setAttribute("role", "alert");
    async function issue() {
      msg.textContent = "";
      const minor = parseMoney(amount.value, cur);
      if (Number.isNaN(minor) || minor < 1) { msg.textContent = "Enter an amount like 25.00."; return; }
      let res;
      try {
        res = await api("POST", "/admin/gift-cards", { do: "issue", amount: minor, recipient: to.value.trim(), message: message.value });
      } catch (e) {
        msg.textContent = e.message;
        return;
      }
      shown = res.code || "";
      note = shown ? "" : "The card is queued; its code goes to the recipient by email.";
      ledger = null;
      if (await load(0)) draw();
    }
    return el("div", { className: "panel-box" }, el("h3", { textContent: "Issue a card" }),
      el("div", { className: "row" }, labelled("Amount", amount)),
      el("div", { className: "row" }, labelled("Recipient email (empty = show the code here)", to)),
      el("div", { className: "row" }, labelled("Message", message)),
      el("div", { className: "row" }, named(button("Issue a card", issue, { className: "primary" }), "Issue a card"), msg));
  }

  function draw() {
    const cur = currency();
    const out = [el("h2", { textContent: "Gift cards" })];
    if (shown) {
      out.push(el("div", { className: "panel-box" }, p("Copy this code now; it is not shown again.", "stock-warn"), copyField(shown)));
    }
    if (note) out.push(p(note, "muted"));
    if (!cards.length) out.push(p("No gift cards yet.", "muted"));
    const body = el("tbody");
    for (const c of cards) {
      const sent = c.sent_at ? when(c.sent_at) : c.status === "scheduled" ? `due ${when(c.send_at)}` : "";
      const actions = cell(named(button("Ledger", () => showLedger(c)), `Ledger of ${cardText(c)}`));
      if (c.status !== "disabled") {
        actions.append(confirmButton("Disable", "Disable: click again", `Disable ${cardText(c)}? Its balance can no longer be spent.`, () => disable(c)));
      }
      body.append(labelRow(HEADS, cell(cardText(c)), cell(money(c.initial, c.currency || cur)), cell(money(c.balance, c.currency || cur)),
        cell(c.source), cell(sent), cell(c.status), actions));
    }
    if (cards.length) out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...HEADS.map((h) => th(h)))), body)));
    if (more) out.push(button("Older cards", more_));
    if (ledger) {
      const rows = el("tbody");
      for (const m of ledger.moves) {
        rows.append(labelRow(LEDGER_HEADS, cell(when(m.at)), cell(money(m.delta, ledger.card.currency || cur)), cell(REASONS[m.reason] || m.reason), cell(m.order || "")));
      }
      out.push(el("h3", { textContent: `Ledger ${cardText(ledger.card)}` }),
        scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...LEDGER_HEADS.map((h) => th(h)))), rows)));
    }
    out.push(issueForm());
    panel().replaceChildren(...out);
  }

  return { open, close };
})();
