// Money and quantity helpers for the quote editor. Amounts are integer minor
// units and quantities are hundredths. The page does no totals: these only
// parse what the owner types and format what the server answers.
const ZERO_DECIMAL = ["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"];
const THREE_DECIMAL = ["BHD", "JOD", "KWD", "OMR", "TND"];
const MAX_SAFE_DIGITS = 15;

// exponent is the number of decimals of a currency's minor unit.
function exponent(cur) {
  const c = String(cur || "").toUpperCase();
  if (ZERO_DECIMAL.includes(c)) return 0;
  if (THREE_DECIMAL.includes(c)) return 3;
  return 2;
}

// digitsToInt turns a string of digits into a number, null when it is too long to be exact.
function digitsToInt(digits) {
  const trimmed = digits.replace(/^0+(?=\d)/, "");
  return trimmed.length > MAX_SAFE_DIGITS ? null : Number(trimmed);
}

// parseMoney reads "1,234.5", "1234.50" or "-20" as minor units; null when it
// is not an amount or has more decimals than the currency has.
function parseMoney(str, cur) {
  const exp = exponent(cur);
  const m = /^(-?)(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d+))?$/.exec(String(str).trim());
  if (!m) return null;
  const frac = m[3] || "";
  if (frac.length > exp) return null;
  const minor = digitsToInt(m[2].replace(/,/g, "") + frac.padEnd(exp, "0"));
  if (minor === null) return null;
  return m[1] && minor !== 0 ? -minor : minor;
}

// parseQty reads a quantity with up to two decimals as hundredths; null for
// zero, negative or too many decimals.
function parseQty(str) {
  const m = /^(\d+)(?:\.(\d{1,2}))?$/.exec(String(str).trim());
  if (!m) return null;
  const h = digitsToInt(m[1] + (m[2] || "").padEnd(2, "0"));
  return h === null || h < 1 || h > 1e7 ? null : h;
}

// decimalAmount writes minor units as a plain decimal: "6800.00", "500" for JPY.
function decimalAmount(minor, cur) {
  const exp = exponent(cur);
  const neg = minor < 0;
  let s = String(Math.abs(minor));
  if (exp > 0) {
    s = s.padStart(exp + 1, "0");
    s = `${s.slice(0, -exp)}.${s.slice(-exp)}`;
  }
  return neg ? `-${s}` : s;
}

// formatMoney is for display only: the number is shown, never computed with.
function formatMoney(minor, cur) {
  const exp = exponent(cur);
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency: cur }).format(minor / 10 ** exp);
  } catch {
    return `${cur} ${decimalAmount(minor, cur)}`;
  }
}

// formatQty writes hundredths as a quantity: 1400 is "14", 150 is "1.5".
function formatQty(h) {
  const whole = Math.floor(h / 100);
  const frac = String(h % 100).padStart(2, "0").replace(/0+$/, "");
  return frac ? `${whole}.${frac}` : String(whole);
}

if (typeof module !== "undefined") {
  module.exports = { exponent, parseMoney, parseQty, decimalAmount, formatMoney, formatQty };
}
