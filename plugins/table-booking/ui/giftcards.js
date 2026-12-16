// Gift cards: the desk redeem panel, the outstanding total, the card list and
// the owner's issue, adjust and void actions. Loaded after app.js, which owns
// the shared helpers ($, el, say, api, button, confirmButton, state, the money
// functions); every name added here starts with gift or GIFT. Text is set with
// textContent or value, never as markup, and card data is never put in a URL:
// codes go in request bodies only.
const GIFT = {
  title: "Gift cards", outstanding: "Outstanding", redeemTitle: "Redeem at the desk", code: "Card code", check: "Check",
  balance: "Balance", validUntil: "Valid until", billLabel: "Bill to take off", redeem: "Redeem", use: "Use: ",
  done: (left) => `Done. ${left} left.`, usedDone: (name) => `Done. ${name} used.`, usesLeft: "1 use of",
  notUsable: (why) => `This card cannot be used: ${why}.`, filter: "Find by last four or name", exportCsv: "Export CSV",
  empty: "No gift cards yet.", cols: ["Code", "To", "Value", "Left", "State"], noRecipient: "-",
  state: { scheduled: "Sends", active: "Active", spent: "Spent", expired: "Expired", void: "Void", pending: "Waiting for payment" },
  issueTitle: "Issue a card", amount: "Amount", to: "To (name)", email: "To (email)", message: "Message", sendOn: "Send on (YYYY-MM-DD)",
  reason: "Reason", issue: "Issue", issued: (code) => `Card issued. Give this code to the guest: ${code}`,
  adjust: "Adjust", adjustHint: "Amount, plus or minus", void: "Void", voidArmed: "Confirm void",
  voidHint: "Click Confirm void to end this card. No money moves: refund the buyer in Stripe.",
  adjusted: (left) => `Adjusted. ${left} left.`, voided: "Card voided.", needReason: "Write a reason first.", copy: "Copy", copied: "Copied.", copyFailed: "Select the text and copy it.",
  errors: {
    not_found: "No card with that code.", insufficient: "Not enough left on the card.", expired: "That card has expired.", void: "That card is void.",
    refused: "The card could not be changed.", "not allowed": "Only the owner can do this.",
    unavailable: "Gift cards are unavailable right now. Try again.", "Setup is unavailable right now.": "Gift cards are unavailable right now. Try again.",
    "no site address": "Set the site address and add a Reserve page first.",
  },
};
const GIFT_MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

const gift = { cards: [], outstanding: 0, currency: "EUR", q: "" };

const giftOwner = () => Boolean(state.status && state.status.role === "owner");

// giftDate is "22 Dec 2031" for an RFC 3339 timestamp, "" for anything else.
function giftDate(ts) {
  const d = new Date(ts || "");
  if (Number.isNaN(d.getTime())) return "";
  return `${d.getUTCDate()} ${GIFT_MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
}

// giftRun runs an action and shows a refusal with the fixed text of its code.
async function giftRun(fn) {
  try { return await fn(); } catch (e) { say(GIFT.errors[e.message] || e.message, true); return undefined; }
}

async function openGiftcards() {
  const data = await giftRun(() => api("GET", "/admin/giftcards", null, gift.q ? { q: gift.q } : undefined));
  if (!data) return;
  gift.cards = Array.isArray(data.cards) ? data.cards : [];
  gift.outstanding = Number.isSafeInteger(data.outstanding) ? data.outstanding : 0;
  gift.currency = typeof data.currency === "string" ? data.currency : "EUR";
  renderGiftcards();
}

function giftMoney(cents) { return moneyText(cents, gift.currency, currencyExp()); }

function renderGiftcards() {
  const kids = [
    el("h2", { id: "gift-outstanding", textContent: `${GIFT.outstanding} ${giftMoney(gift.outstanding)}` }),
    giftRedeemPanel(),
  ];
  if (giftOwner()) kids.push(giftIssuePanel());
  kids.push(giftToolbar(), giftTable());
  $("#panel-giftcards").replaceChildren(...kids);
}

// The redeem panel keeps the checked code only in this closure.
function giftRedeemPanel() {
  const box = el("div", { className: "gift-redeem", id: "gift-redeem" });
  const code = el("input", { type: "text", name: "code", autocomplete: "off", placeholder: GIFT.code, maxLength: 40 });
  const result = el("div", { className: "gift-result" });
  const after = async (text) => { say(text); code.value = ""; result.replaceChildren(); await openGiftcards(); };
  const showCard = (c) => {
    const kids = [];
    const value = c.kind === "experience" ? `${GIFT.usesLeft} ${c.experience}${c.party ? ` for ${c.party}` : ""}` : giftMoney(c.balance);
    kids.push(el("p", { textContent: `${c.kind === "experience" ? value : `${GIFT.balance} ${value}`} / ${GIFT.validUntil} ${giftDate(c.valid_until)}` }));
    const usable = c.state === "active" && !c.expired;
    if (!usable) {
      kids.push(el("p", { className: "muted", textContent: GIFT.notUsable(c.expired ? "expired" : c.state) }));
    } else if (c.kind === "experience") {
      const name = `${c.experience}${c.party ? ` for ${c.party}` : ""}`;
      if (c.uses_left > 0) kids.push(button(GIFT.use + name, () => giftRun(async () => { await api("POST", "/admin/giftcards/redeem", { code: code.value, use: true }); await after(GIFT.usedDone(name)); })));
    } else {
      const amount = el("input", { type: "text", name: "amount", inputMode: "decimal", placeholder: GIFT.billLabel });
      const go = button(GIFT.redeem, () => giftRun(async () => {
        parseMoney(amount.value, currencyExp());
        const res = await api("POST", "/admin/giftcards/redeem", { code: code.value, amount: amount.value.trim() });
        await after(GIFT.done(giftMoney(res.left)));
      }));
      amount.addEventListener("input", () => {
        let label = GIFT.redeem;
        try { label = `${GIFT.redeem} ${giftMoney(parseMoney(amount.value, currencyExp()))}`; } catch { /* keep the plain label */ }
        go.textContent = label;
      });
      kids.push(el("label", {}, `${GIFT.billLabel} `, amount), go);
    }
    result.replaceChildren(...kids);
  };
  box.append(el("h3", { textContent: GIFT.redeemTitle }), code, button(GIFT.check, async () => {
    result.replaceChildren();
    const c = await giftRun(() => api("POST", "/admin/giftcards/check", { code: code.value }));
    if (c) { say(""); showCard(c); }
  }), result);
  return box;
}

function giftIssuePanel() {
  const f = {
    amount: el("input", { type: "text", name: "amount", inputMode: "decimal" }),
    to: el("input", { type: "text", name: "recipient_name", maxLength: 100 }),
    email: el("input", { type: "email", name: "recipient_email", maxLength: 200 }),
    message: el("textarea", { name: "message", rows: 2, maxLength: 300 }),
    sendOn: el("input", { type: "text", name: "send_on", placeholder: "YYYY-MM-DD" }),
    reason: el("input", { type: "text", name: "reason", maxLength: 200 }),
  };
  const box = el("div", { className: "gift-issue", id: "gift-issue" }, el("h3", { textContent: GIFT.issueTitle }));
  for (const [label, node] of [[GIFT.amount, f.amount], [GIFT.to, f.to], [GIFT.email, f.email], [GIFT.message, f.message], [GIFT.sendOn, f.sendOn], [GIFT.reason, f.reason]]) {
    box.append(el("label", {}, `${label} `, node));
  }
  box.append(button(GIFT.issue, () => giftRun(async () => {
    parseMoney(f.amount.value, currencyExp());
    const res = await api("POST", "/admin/giftcards", {
      amount: f.amount.value.trim(), recipient_name: f.to.value.trim(), recipient_email: f.email.value.trim(),
      message: f.message.value.trim(), send_on: f.sendOn.value.trim(), reason: f.reason.value.trim(),
    });
    await openGiftcards();
    say(GIFT.issued(res.code));
  })));
  return box;
}

function giftToolbar() {
  const q = el("input", { type: "search", name: "q", value: gift.q, placeholder: GIFT.filter, maxLength: 100 });
  q.addEventListener("change", () => { gift.q = q.value.trim(); return openGiftcards(); });
  const csv = el("div", { className: "gift-csv", id: "gift-csv" });
  return el("div", { className: "gift-toolbar" }, q, button(GIFT.exportCsv, () => giftShowCsv(csv)), csv);
}

// giftShowCsv fetches the CSV through the bridge and shows it in a read-only
// box to copy: the sandboxed page cannot start a download.
async function giftShowCsv(box) {
  const res = await hatamoto.route("GET", "/admin/giftcards", null, { format: "csv" });
  if (typeof res?.status !== "number" || res.status !== 200) { say(GIFT.errors.unavailable, true); return; }
  const text = el("textarea", { name: "csv", readOnly: true, rows: 8, value: res.body || "" });
  const copy = button(GIFT.copy, () => {
    text.select();
    say(document.execCommand("copy") ? GIFT.copied : GIFT.copyFailed, false);
  });
  box.replaceChildren(text, copy);
}

function giftStateText(c) {
  if (c.state === "scheduled") return `${GIFT.state.scheduled} ${giftDate(c.send_at)}`;
  return GIFT.state[c.state] || c.state;
}

function giftTable() {
  if (!gift.cards.length) return el("p", { className: "muted", textContent: GIFT.empty });
  const head = el("tr", {}, ...GIFT.cols.map((c) => el("th", { textContent: c })));
  const rows = gift.cards.map(giftRow);
  return el("table", { className: "gift-table", id: "gift-table" }, el("thead", {}, head), el("tbody", {}, ...rows));
}

function giftRow(c) {
  const exp = c.kind === "experience";
  const name = `${c.experience}${c.party ? ` for ${c.party}` : ""}`;
  const value = exp ? name : giftMoney(c.amount);
  const left = exp ? (c.uses > 0 ? GIFT.usesLeft + " " + name : "-") : giftMoney(c.balance);
  const row = el("tr", { id: `gift-row-${c.id}` },
    el("td", { textContent: `...${c.tail}` }), el("td", { textContent: c.recipient || GIFT.noRecipient }),
    el("td", { textContent: value }), el("td", { textContent: left }), el("td", { textContent: giftStateText(c) }));
  if (giftOwner() && (c.state === "active" || c.state === "scheduled")) row.append(el("td", {}, giftOwnerActions(c, exp)));
  return row;
}

function giftOwnerActions(c, exp) {
  const box = el("div", { className: "gift-actions" });
  const amount = el("input", { type: "text", name: "adjust", inputMode: "decimal", placeholder: GIFT.adjustHint });
  const reason = el("input", { type: "text", name: "reason", maxLength: 200, placeholder: GIFT.reason });
  const needReason = () => {
    const text = reason.value.trim();
    if (!text) say(GIFT.needReason, true);
    return text;
  };
  if (!exp) {
    box.append(amount, button(GIFT.adjust, () => giftRun(async () => {
      const text = needReason();
      if (!text) return;
      const m = /^([+-]?)(.*)$/.exec(amount.value.trim());
      parseMoney(m[2], currencyExp());
      const res = await api("POST", `/admin/giftcards/${c.id}/adjust`, { amount: m[1] + m[2].trim(), reason: text });
      await openGiftcards();
      say(GIFT.adjusted(giftMoney(res.left)));
    })));
  }
  box.append(reason, confirmButton(GIFT.void, GIFT.voidArmed, GIFT.voidHint, () => giftRun(async () => {
    const text = needReason();
    if (!text) return;
    await api("POST", `/admin/giftcards/${c.id}/void`, { reason: text });
    await openGiftcards();
    say(GIFT.voided);
  })));
  return box;
}

if (typeof module !== "undefined") module.exports = { openGiftcards, renderGiftcards, gift, GIFT };
