// Private dining pipeline: the enquiries of the /enquire form as five columns
// (New, Replied, Deposit asked, Booked, Lost). Loaded after app.js, which owns
// the shared helpers ($, el, say, api, run, button, confirmButton, select and
// the money functions); every name added here starts with enq or ENQ. Text is
// set with textContent or value, never as markup.
const ENQ = {
  columns: [["new", "New"], ["replied", "Replied"], ["deposit_requested", "Deposit asked"], ["booked", "Booked"], ["lost", "Lost"]],
  reply: "Reply", send: "Send reply", deposit: "Request deposit", amount: "Amount", markLost: "Mark lost", lostArmed: "Confirm lost",
  lostHint: "Click Confirm lost to close this enquiry and release its hold.",
  markBooked: "Mark booked", refund: "Refund the deposit", noKeys: "Add your Stripe keys in Settings to request deposits.",
  lostCount: (n) => `${n} this month`, notMailed: "Owner mail not sent", empty: "No enquiries yet.",
  areaLabel: "Hold area", noArea: "No area hold", exclusive: "whole venue", noSpace: "No space chosen",
  replySent: "Reply sent.", booked: "Booked.", lost: "Marked lost.", refunding: "Marked lost. The deposit is on its way back.",
  linkSent: "Deposit link sent.", linkNotMailed: "The deposit link was created but the mail was not sent. Link: ",
  emptyReply: "Write a reply first.", guests: (n) => (n === 1 ? "1 guest" : `${n} guests`),
  payment: { pending: "waiting for payment", paid: "paid", refund_due: "refund due", refunded: "refunded", refund_failed: "refund failed", expired: "link expired" },
};
const ENQ_DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const ENQ_MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

const enq = { rows: [], areas: [], ready: false, lost: 0 };

async function openEnquiries() {
  const data = await run(() => api("GET", "/admin/enquiries"));
  if (!data) return;
  enq.rows = Array.isArray(data.enquiries) ? data.enquiries : [];
  enq.areas = Array.isArray(data.areas) ? data.areas : [];
  enq.ready = Boolean(data.deposits_ready);
  enq.lost = Number.isInteger(data.lost_this_month) ? data.lost_this_month : 0;
  renderEnquiries();
}

function renderEnquiries() {
  const board = el("div", { className: "enq-board" });
  for (const [status, label] of ENQ.columns) {
    const rows = enq.rows.filter((r) => r.status === status);
    const head = el("h2", { textContent: label });
    if (status === "lost") head.append(el("span", { className: "muted", textContent: ` ${ENQ.lostCount(enq.lost)}` }));
    board.append(el("div", { className: "enq-col", id: `enq-col-${status}` }, head, ...rows.map(enquiryCard)));
  }
  const kids = enq.rows.length ? [board] : [el("p", { className: "muted", textContent: ENQ.empty }), board];
  $("#panel-enquiries").replaceChildren(...kids);
}

// enqDate is "Sat 16 Jan" for a YYYY-MM-DD day.
function enqDate(day) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day || "");
  if (!m) return String(day || "");
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return `${ENQ_DAYS[d.getUTCDay()]} ${Number(m[3])} ${ENQ_MONTHS[Number(m[2]) - 1]}`;
}

function enqLine(text, className = "") {
  return el("p", { className, textContent: text });
}

// enqAfter runs an action, shows its message and reloads the list.
async function enqAfter(act, message) {
  const res = await run(act);
  if (res === undefined) return;
  await openEnquiries();
  const text = typeof message === "function" ? message(res) : message;
  if (text) say(text);
}

async function sendReply(id, text) { return api("POST", `/admin/enquiries/${id}/reply`, { text }); }
async function requestDeposit(id, cents, areaId) { return api("POST", `/admin/enquiries/${id}/deposit`, areaId ? { amount_cents: cents, area_id: areaId } : { amount_cents: cents }); }
async function setStatus(id, status, extra) { return api("POST", `/admin/enquiries/${id}/status`, { status, ...extra }); }

function enquiryCard(row) {
  const card = el("div", { className: "enq-card", id: `enq-card-${row.id}` });
  card.append(el("h3", { textContent: `${row.name}, ${row.party}` }));
  const when = row.at_time ? `${enqDate(row.day)} ${row.at_time}` : enqDate(row.day);
  card.append(enqLine([when, row.space_name || ENQ.noSpace, row.exclusive ? ENQ.exclusive : ""].filter(Boolean).join(", ")));
  const extra = [row.occasion, row.budget && `Budget ${row.budget}`].filter(Boolean).join(", ");
  if (extra) card.append(enqLine(extra));
  card.append(enqLine([row.email, row.phone].filter(Boolean).join(", "), "muted"));
  if (row.notes) card.append(enqLine(row.notes, "enq-notes"));
  if (!row.owner_mailed) card.append(enqLine(ENQ.notMailed, "muted"));
  if (Number.isSafeInteger(row.deposit_cents)) {
    const pay = row.payment;
    const state = pay && ENQ.payment[pay.status] ? `, ${ENQ.payment[pay.status]}` : "";
    card.append(enqLine(moneyText(row.deposit_cents, row.currency, currencyExp()) + state, "enq-money"));
  }
  for (const rep of Array.isArray(row.replies) ? row.replies : []) card.append(enqLine(rep.text, "enq-reply"));
  card.append(enquiryActions(row));
  return card;
}

function enquiryActions(row) {
  const box = el("div", { className: "enq-actions" });
  const paid = row.payment && (row.payment.status === "paid" || row.payment.status === "refund_failed");
  const refund = el("input", { type: "checkbox", name: "refund" });
  const open = row.status === "new" || row.status === "replied" || row.status === "deposit_requested";
  if (open) {
    const text = el("textarea", { rows: 3, maxLength: 4000, name: "reply", placeholder: ENQ.reply });
    box.append(text, button(ENQ.send, () => {
      const value = text.value.trim();
      if (!value) { say(ENQ.emptyReply, true); return undefined; }
      return enqAfter(() => sendReply(row.id, value), ENQ.replySent);
    }));
    let area = null;
    if (!row.space_name && enq.areas.length) {
      area = select([[0, ENQ.noArea], ...enq.areas.map((a) => [a.id, a.name])], 0);
      box.append(el("label", {}, `${ENQ.areaLabel} `, area));
    }
    const areaId = () => (area ? Number(area.value) || 0 : 0);
    const amount = el("input", { type: "text", name: "amount", inputMode: "decimal", placeholder: ENQ.amount, disabled: !enq.ready });
    const ask = button(ENQ.deposit, () => enqAfter(async () => {
      const cents = parseMoney(amount.value, currencyExp());
      return requestDeposit(row.id, cents, areaId());
    }, (res) => (res.mailed ? ENQ.linkSent : ENQ.linkNotMailed + res.checkout_url)), { disabled: !enq.ready });
    if (!enq.ready) ask.title = ENQ.noKeys;
    box.append(el("label", {}, `${ENQ.amount} `, amount), ask);
    if (!enq.ready) box.append(enqLine(ENQ.noKeys, "muted"));
    box.append(button(ENQ.markBooked, () => enqAfter(() => setStatus(row.id, "booked", areaId() ? { area_id: areaId() } : {}), ENQ.booked)));
  }
  if (paid) box.append(el("label", { className: "check" }, refund, ` ${ENQ.refund}`));
  if (row.status !== "lost") {
    box.append(confirmButton(ENQ.markLost, ENQ.lostArmed, ENQ.lostHint,
      () => enqAfter(() => setStatus(row.id, "lost", refund.checked ? { refund: true } : {}), refund.checked ? ENQ.refunding : ENQ.lost)));
  } else if (paid) {
    box.append(button(ENQ.refund, () => enqAfter(() => setStatus(row.id, "lost", { refund: true }), ENQ.refunding)));
  }
  return box;
}

if (typeof module !== "undefined") module.exports = { openEnquiries, renderEnquiries, enquiryCard, enq, ENQ };
