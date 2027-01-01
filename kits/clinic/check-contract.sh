#!/usr/bin/env bash
# check-contract.sh: acceptance of kits/clinic/kit.json and README.md against the plugin schema files
# and the shape the clinic kit promises. jq and grep only, no network.
# Usage: bash kits/clinic/check-contract.sh
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=kits/clinic
kj=$d/kit.json
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }

# K1: kit schemas are the plugin kit-schemas files (and the condition reference copy), same fields.
# The kit alone bounds the service summary and price note (maxLength); only those two keys are ignored here.
p=""
while read -r slug file; do
  diff -q <(jq -S --arg s "$slug" '.schemas[]? | select(.slug == $s) | .schema | if $s == "service" then del(.properties.summary.maxLength, .properties.price_note.maxLength) else . end' "$kj") <(jq -S . "$file") >/dev/null || p+="schema $slug differs from $file"$'\n'
done <<'EOF'
service plugins/service-booking/kit-schemas/service.json
team-member plugins/service-booking/kit-schemas/team-member.json
service-booking-page plugins/service-booking/kit-schemas/service-booking-page.json
intake-page plugins/patient-intake/kit-schemas/intake-page.json
condition kits/clinic/contract/condition.json
EOF
p+=$(jq -r '
  [.schemas[] | select(.slug == "team-member") | .schema.properties | keys[]] as $k
  | ["profession","regulator","registration_number","register_url","languages","offers_video"][] | select(. as $f | $k | index($f) | not) | "team-member lacks " + .' "$kj")
[ -z "$p" ] && ok K1 "schemas equal the plugin kit-schemas files and the condition copy; team-member has the credential fields" || bad K1 "$p"

# K1b: summary and price note are bounded, so core's admin shows a plain box, not the rich editor
p=$(jq -r '.schemas[] | select(.slug == "service" or .slug == "condition") | .slug as $s | .schema.properties | (.summary, .price_note) | select(. != null and .maxLength == null) | "unbounded field in " + $s' "$kj")
[ -z "$p" ] && ok K1b "summary and price note have a maxLength" || bad K1b "$p"

# K2: types, order, addresses
p=$(jq -r '
  (if [.schemas[] | [.slug, .name, .settings.url_pattern, .settings.archive_path]] == [
      ["service","Treatments","/treatments/{slug}","/treatments"],
      ["team-member","Practitioners","/practitioners/{slug}","/practitioners"],
      ["condition","Conditions","/conditions/{slug}","/conditions"],
      ["service-booking-page","Booking pages","/{path}",null],
      ["intake-page","Form pages","/{path}",null]] then empty else "schema slugs, names or addresses" end)' "$kj")
[ -z "$p" ] && ok K2 "five content types with their addresses" || bad K2 "$p"

# K3: plugins (ranges follow each plugin.json), theme, sdk, requires, top-level keys
p=$(jq -r '
  (if .plugins | map(.name) == ["service-booking","patient-intake","reviews","form-alerts","subscriber-sync","popups"] then empty else "plugin names" end),
  (if [.plugins[].grant] | all(. == "all") then empty else "a plugin grant is not all" end),
  (if [.plugins[] | has("settings")] | any then "plugin settings in a kit" else empty end),
  (if .themes == [{"name":"ikigai","range":">=0.4.0 <1.0.0","activate":true}] then empty else "theme" end),
  (if .sdk == "^0.36" then empty else "sdk must be ^0.36" end),
  (if .requires == ["forms.autocomplete","kit.forms"] then empty else "requires must be [forms.autocomplete, kit.forms]" end),
  (if .switches == {"homepage":"home"} then empty else "switches" end),
  (if (keys - ["name","version","kit","sdk","title","description","requires","plugins","themes","schemas","forms","pages","menus","switches"]) == [] then empty else "unexpected top-level key" end)' "$kj")
while read -r name range; do
  want=$(jq -r '"^" + (.version | split(".")[0:2] | join("."))' "plugins/$name/plugin.json")
  [ "$range" = "$want" ] || p+="plugin $name range $range, plugin.json says $want"$'\n'
done < <(jq -r '.plugins[] | [.name, .range] | @tsv' "$kj")
[ -z "$p" ] && ok K3 "six plugins with ranges from plugin.json, ikigai, sdk, requires kit.forms" || bad K3 "$p"

# K4: the contact form
p=$(jq -r '
  (if [.forms[]? | .slug] == ["contact"] then empty else "forms must be [contact]" end),
  (if [.forms[0].fields[]? | .name] == ["name","email","phone","message"] then empty else "contact field names" end),
  (if [.forms[0].fields[]? | .required] == [true,true,false,true] then empty else "contact required flags" end),
  (if [.forms[0].fields[]? | select(.name == "message") | .help_text // ""] | (.[0] // "") | contains("health details") then empty else "message help text" end),
  (if .forms[0].settings | .retention_days == 365 and .no_ip == true then empty else "contact settings" end)' "$kj")
[ -z "$p" ] && ok K4 "contact form: four fields, 365 days, no IP" || bad K4 "$p"

# K5: pages, parents, menus
p=$(jq -r '
  (if .pages | map(.slug) == ["home","new-patients","fees","video-appointments","visit","about","faq","policies","privacy","contact","appointments","details","confirmed","my-appointment","gift-vouchers","voucher","intake","done"] then empty else "page slugs" end),
  (if [.pages[] | select(.parent != null) | "\(.slug)>\(.parent)"] == ["details>appointments","confirmed>appointments","done>intake"] then empty else "page parents" end),
  (if [.menus[] | select(.location == "header") | .items[].label] == ["Treatments","Conditions","Practitioners","New patients","Fees","Book"] then empty else "header labels" end),
  (if [.menus[] | select(.location == "footer") | .items[].label] == ["Visit us","Video appointments","Policies","FAQ","Privacy","Contact","Manage my booking","About"] then empty else "footer labels" end)' "$kj")
[ -z "$p" ] && ok K5 "18 pages with parents, header 6 and footer 8" || bad K5 "$p"

# K6: reviews on no page, no entries, no comments
p=$(jq -r '
  (if [.pages[].blocks[]? | select(.type == "reviews" or .props.anchor? == "reviews")] | length == 0 then empty else "reviews placed on a page" end),
  (if has("entries") then "entries in a kit" else empty end),
  (if .switches | has("comments") then "switches.comments" else empty end),
  (if [.schemas[].settings | has("comments")] | any then "settings.comments on a schema" else empty end)' "$kj")
for s in plugins/reviews/sections/*.html; do
  t=$(basename "$s" .html)
  jq -e --arg t "$t" '[.pages[].blocks[]? | select(.type == $t)] | length == 0' "$kj" >/dev/null || p+="block of the reviews section $t"$'\n'
done
[ -z "$p" ] && ok K6 "reviews on no page, no entries, comments off" || bad K6 "$p"

# K7: README
r=$d/README.md
p=""
for h in "After applying" "Why reviews are not placed" "Updating an existing site"; do
  [ "$(grep -c "^## $h\$" "$r")" = 1 ] || p+="README lacks ## $h"$'\n'
done
n=$(awk '/^## /{on = ($0 == "## After applying")} on && /^[0-9]+\. /{c++} END{print c + 0}' "$r")
[ "$n" = 14 ] || p+="After applying has $n numbered steps, want 14"$'\n'
for w in "business associate agreement" "link key" "retention"; do
  tr -s " \n" "  " <"$r" | grep -qi "$w" || p+="README does not mention: $w"$'\n'
done
[ -z "$p" ] && ok K7 "README headings, 14 steps, key phrases" || bad K7 "$p"

[ "$fails" = 0 ] || { echo "check-contract: $fails check(s) failed"; exit 1; }
echo "check-contract: kits/clinic matches the contract"
