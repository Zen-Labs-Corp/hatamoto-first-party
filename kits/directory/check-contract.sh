#!/usr/bin/env bash
# check-contract.sh: the checks of kits/directory/CONTRACT.md (section "Checks") and of kit.json against
# the contract sources (schemas, forms.md) and the brief (counts, menus, pages, owner markers).
# Usage: bash kits/directory/check-contract.sh
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=kits/directory
c=$d/CONTRACT.md
k=$d/kit.json
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }

# C1: the 11 numbered headings, exact
want=$(printf '## %s\n' '1. Budgets' '2. Sections' '3. Partials' '4. Funcs' '5. Builder sources' '6. Query keys' '7. Routes' '8. Settings' '9. Tables' '10. Runs' '11. Pages')
if [ "$(grep '^## [0-9]' "$c")" = "$want" ]; then ok C1 "11 numbered sections in order"; else bad C1 "headings differ from the 11 expected sections"; fi

# C2: every table row has a known Owner
p=$(awk -F'|' '/^## 11\./{on=0;next} /^## [0-9]+\./{on=1;next} on && /^\| / && !/^\| Name / && !/^\|---/ {o=$4; gsub(/ /,"",o); if (o !~ /^(E1|E2|E3|E4|E5|kit|site-type|theme|core|none)$/) print "bad owner: " $0}' "$c")
[ -z "$p" ] && ok C2 "every row of sections 1 to 10 has a known Owner" || bad C2 "$p"

# C3: neutral words in sections 1 to 10
p=$(awk '/^## 1\./{on=1} /^## 11\./{on=0} on' "$c" | grep -inwE 'business(es)?|shops?|directory|places?' || true)
[ -z "$p" ] && ok C3 "no directory word in sections 1 to 10" || bad C3 "$p"

# C4: spelling of the suggests run key
if [ "$(grep -c 'runs\[\]\.suggests' "$c")" -ge 1 ] && ! grep -q 'runs\.suggests' "$c"; then ok C4 "runs[].suggests spelling"; else bad C4 "runs[].suggests spelling"; fi

# C5: route count, 20 pages + routes <= 64
n=$(awk '/^## 7\./{on=1;next} /^## /{on=0} on && /^\| `(GET|POST) /' "$c" | wc -l)
if [ $((20 + n)) -le 64 ]; then ok C5 "$n routes, 20 + $n <= 64"; else bad C5 "$n routes, 20 + $n > 64"; fi

# K1: kit.json schemas are the three flat files, in order
if jq -e --slurpfile l $d/listing.schema.json --slurpfile ca $d/category.schema.json --slurpfile a $d/area.schema.json \
  '.schemas == [$l[0], $ca[0], $a[0]]' "$k" >/dev/null; then ok K1 "kit.json schemas equal the schema files"; else bad K1 "kit.json schemas differ from listing, category, area schema files"; fi

# K2: kit.json forms are the Kit forms array of forms.md, verbatim
f=$(mktemp)
trap 'rm -f "$f"' EXIT
awk '/^## Kit forms array/{on=1;next} on && /^```json$/{blk=1;next} blk && /^```$/{exit} blk' $d/forms.md >"$f"
if jq -e -S --slurpfile f "$f" '.forms == $f[0]' "$k" >/dev/null && [ -s "$f" ]; then ok K2 "kit.json forms equal the forms.md array"; else bad K2 "kit.json forms differ from the forms.md array"; fi

# K3: counts, top level, requires, switches, grants
p=$(jq -r '
  (if (.plugins | length) == 4 and (.themes | length) == 1 and (.schemas | length) == 3 and (.pages | length) == 20 and (.forms | length) == 4 then empty else "counts" end),
  (if .pages | map(.slug) == ["home","search","categories","areas","add-business","claim","sign-in","account","alerts","advertise","review-policy","ranking","content-rules","report","about","contact","terms","privacy","cookies","guides"] then empty else "page slugs differ from contract section 11" end),
  (if .requires == ["forms.autocomplete","kit.forms","kit.theme-settings","plugin.page-sections","plugin.suggest-edits"] then empty else "requires" end),
  (if .switches == {"homepage":"home"} then empty else "switches" end),
  (if [.plugins[].grant] | all(. == "all") then empty else "a plugin grant is not all" end),
  (if .plugins | map(.name) == ["listings","form-alerts","subscriber-sync","share-buttons"] then empty else "plugin names" end),
  (if .theme_settings == {"hinata":{"listing_archive_url":"/search"}} then empty else "theme_settings" end),
  (if has("settings") or ([.plugins[] | has("settings")] | any) then "plugin settings in a kit" else empty end)' "$k")
[ -z "$p" ] && ok K3 "counts, slugs, requires, switches, grants" || bad K3 "$p"

# K4: menus, each url a kit page
p=$(jq -r '
  (.pages | map("/" + .slug)) as $paths
  | (if [.menus[] | select(.location == "header") | .items[].label] == ["Categories","Areas","Search","Guides","Add your business","Sign in"] then empty else "header labels" end),
    (if [.menus[] | select(.location == "footer") | .items[].label] == ["About","Contact","Advertise","How we check reviews","How results are ranked","Content rules","Report a problem","Terms","Privacy","Cookies"] then empty else "footer labels" end),
    (.menus[].items[] | select(.url as $u | $paths | index($u) | not) | "menu url is no kit page: " + .url)' "$k")
[ -z "$p" ] && ok K4 "menus: 6 header, 10 footer, every url a kit page" || bad K4 "$p"

# K5: the sections and forms each page holds
p=$(jq -r '
  def types(s): [.pages[] | select(.slug == s) | .blocks[].type];
  def prop(s; t; key): [.pages[] | select(.slug == s) | .blocks[] | select(.type == t) | .props[key]][0];
  def has_body(s; w): [.pages[] | select(.slug == s) | .blocks[] | .props.body? // "" | select(contains(w))] | length > 0;
  (if types("home") | index("search_hero") and index("placed_entries") and index("latest_reviews") and index("cta") then empty else "home blocks" end),
  (if prop("home"; "search_hero"; "action") == "/search" then empty else "home search action" end),
  (if types("search") | index("listing_search") and index("listing_map") then empty else "search blocks" end),
  (if prop("claim"; "contributor_dashboard"; "mode") == "claim" then empty else "claim mode" end),
  (if prop("sign-in"; "contributor_dashboard"; "mode") == "signin" then empty else "sign-in mode" end),
  (if prop("account"; "contributor_dashboard"; "mode") == "dashboard" then empty else "account mode" end),
  (if types("alerts") | index("listing_alerts") then empty else "alerts block" end),
  (if types("add-business") | index("listing_submit") then empty else "add-business block" end),
  (if types("advertise") | index("placement_plans") then empty else "advertise block" end),
  (if has_body("advertise"; "[form slug=\"advertise\"]") then empty else "advertise form" end),
  (if has_body("report"; "[form slug=\"listing-report\"]") then empty else "report form" end),
  (if has_body("contact"; "[form slug=\"contact\"]") then empty else "contact form" end),
  (if [.pages[] | select(.slug == "categories" or .slug == "areas" or .slug == "guides") | .blocks[].type] | all(. == "content" or . == "entry_list") then empty else "list pages blocks" end),
  (if has_body("cookies"; "sid") then empty else "cookies page names sid" end)' "$k")
[ -z "$p" ] && ok K5 "page blocks and forms as the brief" || bad K5 "$p"

# K6: the owner marker on the 7 text pages and the 3 form pages
p=$(jq -r '["review-policy","ranking","content-rules","about","terms","privacy","cookies","report","contact","advertise"][] as $s
  | (.pages[] | select(.slug == $s)) as $pg
  | select([$pg.blocks[].props.body? // ""] | join(" ") | contains("Replace this text with your own.") | not)
  | "no owner marker on " + $s' "$k")
[ -z "$p" ] && ok K6 "owner marker on 10 pages" || bad K6 "$p"

# K7: nothing a kit must not carry
if jq -e '[.. | strings | select(test("<script|<svg|\\bselect \\*|\\binsert into\\b"; "i"))] | length == 0' "$k" >/dev/null; then ok K7 "no script or SQL"; else bad K7 "script or SQL text in kit.json"; fi

# README: the owner setup and the care permissions
p=""
[ "$(awk '/^## After applying/{on=1;next} /^## /{on=0} on && /^[0-9]+\. /' $d/README.md | wc -l)" -eq 7 ] || p="README After applying must hold 7 numbered steps"
grep -q '^## Updating an existing site' $d/README.md || p="$p"$'\n'"README lacks Updating an existing site"
grep -q 'site\.scripts' $d/README.md && grep -q 'client\.key' $d/README.md || p="$p"$'\n'"README must name site.scripts and client.key"
[ -z "$p" ] && ok R1 "README setup steps, updating section, care permissions" || bad R1 "${p#$'\n'}"

# no en or em dash in the kit folder
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "$d"/* >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi

exit $((fails > 0))
