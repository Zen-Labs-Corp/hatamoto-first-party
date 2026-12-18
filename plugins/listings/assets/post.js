"use strict";
// Turns the marked single-line inputs of the post form into multi-line boxes.
// The form works without it: the input stays one line. No network, no markup
// is built from strings, and no value is read or sent anywhere.
function upgrade(doc) {
  for (const inp of Array.from(doc.querySelectorAll("input[data-lst-textarea]"))) {
    const ta = doc.createElement("textarea");
    ta.name = inp.name;
    if (inp.maxLength > 0) ta.maxLength = inp.maxLength;
    ta.rows = 8;
    ta.value = inp.getAttribute("data-lst-value") || inp.value || "";
    inp.replaceWith(ta);
  }
}
if (typeof module !== "undefined" && module.exports) module.exports = { upgrade };
else if (typeof document !== "undefined") document.addEventListener("DOMContentLoaded", () => upgrade(document));
