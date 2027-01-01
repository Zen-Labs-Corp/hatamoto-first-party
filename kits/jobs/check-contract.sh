#!/usr/bin/env bash
# check-contract.sh: acceptance of kits/jobs/CONTRACT.md, listing.schema.json, company.schema.json and forms.json,
# and of kit.json and README.md against those sources.
# Usage: bash kits/jobs/check-contract.sh   (env HATAMOTO_BIN as scripts/check-kit.sh)
# A2 and A3 run the real checkers (scripts/check-kit.sh on a throwaway kit) and need no change when core's rules move.
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=kits/jobs
c=$d/CONTRACT.md
ls=$d/listing.schema.json
cs=$d/company.schema.json
f=$d/forms.json
kj=$d/kit.json
P=plugins/listings/plugin.json
L=plugins/listings/CONTRACT.md
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }

# names <file> <section number>: the backticked ids in column 1 of the section's table rows
names() {
  awk -v n="## $2." 'index($0, n) == 1 { on = 1; next } /^## / { on = 0 } on && /^\| / && !/^\| Name / && !/^\|---/' "$1" \
    | cut -d'|' -f2 | grep -o '`[^`]*`' | tr -d '`'
}
# sub <file> <section number> <h3 name>: the backticked ids in column 1 of one ### sub-table
sub() {
  awk -v n="## $2." -v h="### $3" 'index($0, n) == 1 { on = 1; next } /^## / { on = 0 } on && $0 == h { s = 1; next } on && /^### / { s = 0 }
    on && s && /^\| / && !/^\| Name / && !/^\|---/' "$1" | cut -d'|' -f2 | grep -o '`[^`]*`' | tr -d '`'
}
# col1 <file> <section number>: the whole Name cell of every row, one per line
col1() {
  awk -F'|' -v n="## $2." 'index($0, n) == 1 { on = 1; next } /^## / { on = 0 } on && /^\| / && !/^\| Name / && !/^\|---/ { print $2 }' "$1"
}

# A1: the 6 sections in order, every table row has a known Owner
want=$'## 1. Kit\n## 2. Schemas\n## 3. Forms\n## 4. Pages\n## 5. Menus\n## 6. Listings additions'
p=""
[ "$(grep '^## ' "$c")" = "$want" ] || p="headings differ from the 6 expected sections"
o=$(awk -F'|' '
  /^## / { idx = 0; next }
  /^\| Name / { idx = 0; for (i = 2; i < NF; i++) { h = $i; gsub(/ /, "", h); if (h == "Owner") idx = i } ; next }
  /^\|---/ { next }
  /^\| / && idx { v = $idx; gsub(/ /, "", v); if (v == "") print "empty Owner: " $2; else if (v !~ /^(listings|listings-submit|listings-packages|listings-responses|listings-fit|listings-jobs-release|jobs-kit|site-type-jobs|realty-theme-jobs|none)$/) print "unknown Owner " v ": " $2 }
  /^\| / && !idx { print "no Owner column before row: " $2 }' "$c")
[ -z "$o" ] || p="$p"$'\n'"$o"
[ -z "$p" ] && ok A1 "6 sections in order, every row has a known Owner" || bad A1 "${p#$'\n'}"

# A2 and A3: a throwaway kit through the real checkers
t=kits/jobs-contract-check
trap 'rm -rf "$t"' EXIT
mkdir -p "$t"
jq -n --slurpfile l "$ls" --slurpfile c "$cs" --slurpfile f "$f" '{name: "jobs-contract-check", version: "0.0.0", kit: 1, sdk: "^0.33",
  title: "Jobs contract check", description: "Throwaway kit for the jobs contract check.",
  requires: ["forms.autocomplete", "kit.forms"], schemas: [$l[0], $c[0]], forms: $f[0]}' >"$t/kit.json"
out=$(scripts/check-kit.sh "$t" 2>&1 || true)
if grep -Eq '^ok +schema shape' <<<"$out"; then ok A2 "schema shape (scripts/check-kit.sh step 3)"; else bad A2 "$(grep -A3 'schema shape' <<<"$out" || echo "$out")"; fi
if grep -Eq '^ok +kit check' <<<"$out"; then ok A3 "kit check, forms (scripts/check-kit.sh step 2)"; else bad A3 "$(grep -A3 'kit check' <<<"$out" || echo "$out")"; fi
rm -rf "$t"

# apply_url must stay a plain link field (core's link_fields rule): only these keys
jq -e '.schema.properties.apply_url | keys == ["description", "format", "title", "type"] or keys == ["format", "title", "type"]' "$ls" >/dev/null \
  || bad A2b "apply_url may hold only type, format, title, description"
grep -q 'link_fields:\[apply_url\]' "$c" || bad A2b "publish_entries create needs link_fields [apply_url]"

# A3 extra: limits core does not enforce for this contract
p=$(jq -r '.[] | . as $fm | $fm.slug as $slug
  | ([$fm.fields[] | select(.type == "file") | .validation.max_mb // 10] | add // 0) as $mb
  | (if $mb > 25 then ["\($slug): file fields add up to \($mb) MB"] else [] end)
  + [$fm.fields[] | select(.type == "file" and (.validation.max_mb // null) == null) | "\($slug): file field \(.id) has no max_mb"]
  + (if ($fm.settings.retention_days | IN(0, 30, 90, 180, 365)) and $fm.settings.no_ip == true and $fm.settings.store_submissions == true then [] else ["\($slug): settings need a valid retention_days, no_ip and store_submissions"] end)
  + (if $slug == "listing-enquiry" and $fm.settings.retention_days != 180 then ["listing-enquiry: retention_days is not 180"] else [] end)
  + [$fm.fields[] | select(.name != .id) | "\($slug): field \(.id) name differs from id"]
  + [$fm.fields[] | select(.id | test("birth|dob|(^|_)age$|gender|nationality|photo|religion|marital")) | "\($slug): forbidden field \(.id)"]
  | .[]' "$f")
jq -e '.[] | select(.slug == "listing-enquiry") | .fields[] | select(.id == "cv" and .type == "file" and .required == true and .validation.accept == ["pdf", "docx"] and .validation.max_mb == 10)' "$f" >/dev/null \
  || p="$p"$'\n'"listing-enquiry needs a required file field cv, accept pdf and docx, max_mb 10"
[ -z "$p" ] && ok A3x "file limits, retention, form settings, field names, cv field" || bad A3x "${p#$'\n'}"

# A4: no job word in the Name column of section 6
w=$(col1 "$c" 6 | grep -iE 'job|employer|candidate|\bcv\b|salary|hiring|hire|resume|recruit|vacanc|applicant|application' || true)
[ -z "$w" ] && ok A4 "no job word in the Name column of section 6" || bad A4 "job word in section 6 Name: $w"

# A5: against listings: no new section, key or cookie; known sections; route and migration budgets
p=""
# section 6 backticked tokens: a route-shaped one (after an optional method) missing from plugin.json is a new route;
# a token of a row not owned by listings must not be a shipped cookie or page_query name
newr=""
while IFS='|' read -r own cell; do
  own=${own// /}
  while read -r tok; do
    [ -n "$tok" ] || continue
    tok=${tok#GET }; tok=${tok#POST }
    if [[ "$tok" == /* ]]; then
      jq -e --arg t "$tok" '[.routes[].path] | index($t)' "$P" >/dev/null && known=1 || known=0
      if [ "$own" = listings ]; then
        [ "$known" = 1 ] || p="$p"$'\n'"listings row names route $tok, not in plugin.json routes"
      elif [ "$known" = 0 ]; then newr="$newr"$'\n'"$tok"
      fi
    elif [ "$own" != listings ] && jq -e --arg t "$tok" '(.cookies + .page_query) | index($t)' "$P" >/dev/null; then
      p="$p"$'\n'"new token $tok equals a shipped cookie or page_query name"
    fi
  done < <(grep -o '`[^`]*`' <<<"$cell" | tr -d '`')
done < <(awk -F'|' '/^## /{on = ($0 ~ /^## 6\./)} on && /^\| / && !/^\| Name / && !/^\|---/ { print $4 "|" $2 }' "$c")
while read -r tok; do
  jq -e --arg t "$tok" '.render_page.sections | index($t)' "$P" >/dev/null || p="$p"$'\n'"section 4 names $tok, not in render_page.sections"
done < <(awk '/^## 4\./ { on = 1; next } /^## / { on = 0 } on' "$c" | grep -oE '`(listing_[a-z_]+|contributor_dashboard|placement_plans|payment_estimate)`' | tr -d '`' | sort -u)
n=$(printf '%s\n' "$newr" | grep -c . || true)
r=$(jq '.routes | length' "$P")
[ $((n + r)) -le 64 ] || p="$p"$'\n'"routes $r + $n exceed 64"
for m in $(col1 "$c" 6 | grep -oE '[0-9]{3}_[a-z_]+\.sql'); do
  [ "${m%%_*}" -ge 106 ] || p="$p"$'\n'"migration $m is below 106"
  # a migration the contract names may have shipped since, under the same name; another file on its number is a clash
  other=$(ls plugins/listings/migrations | grep "^${m%%_*}_" | grep -vxF "$m" || true)
  [ -z "$other" ] || p="$p"$'\n'"migration number ${m%%_*} is taken by $other"
done
for a in status featured; do
  grep -qx "$a" <(names "$L" 12) || p="$p"$'\n'"default attr $a is not in listings section 12"
done
[ -z "$p" ] && ok A5 "no new section, key or cookie; sections known; $((n + r)) of 64 routes; migrations 106 and up, none clashing" || bad A5 "${p#$'\n'}"

# A6: the contract tables equal the JSON files
p=""
for pair in "listing:$ls" "company:$cs"; do
  h=${pair%%:*}; s=${pair#*:}
  k=$(diff <(sub "$c" 2 "$h") <(jq -r '.schema["x-hm-order"][]' "$s") || true)
  [ -z "$k" ] || p="$p"$'\n'"section 2 $h order differs from x-hm-order:"$'\n'"$k"
  k=$(diff <(jq -r '.schema["x-hm-order"][]' "$s" | sort) <(jq -r '.schema.properties | keys[]' "$s" | sort) || true)
  [ -z "$k" ] || p="$p"$'\n'"$h x-hm-order differs from the properties:"$'\n'"$k"
done
jq -e 'map(.slug) == ["listing-enquiry", "listing-report", "contact"]' "$f" >/dev/null \
  || p="$p"$'\n'"forms.json must hold exactly the slugs listing-enquiry, listing-report, contact in order"
[ "$(names "$c" 3 | tr '\n' ' ')" = "listing-enquiry listing-report contact " ] \
  || p="$p"$'\n'"section 3 must list the 3 form slugs in order"
while IFS='|' read -r slug cell; do
  k=$(diff <(grep -o '`[^`]*`' <<<"$cell" | tr -d '`') <(jq -r --arg s "$slug" '.[] | select(.slug == $s) | .fields | sort_by(.position)[].id' "$f") || true)
  [ -z "$k" ] || p="$p"$'\n'"section 3 $slug fields differ from forms.json:"$'\n'"$k"
done < <(awk -F'|' '/^## /{on = ($0 ~ /^## 3\./)} on && /^\| `/ { s = $2; gsub(/[ `]/, "", s); print s "|" $3 }' "$c")
[ -z "$p" ] && ok A6 "contract sections 2 and 3 match the schemas and forms.json" || bad A6 "${p#$'\n'}"

# K1: kit.json schemas are the two flat files, in order
if jq -e --slurpfile l "$ls" --slurpfile co "$cs" '.schemas == [$l[0], $co[0]]' "$kj" >/dev/null; then ok K1 "kit.json schemas equal the schema files"; else bad K1 "kit.json schemas differ from the listing and company schema files"; fi

# K2: kit.json forms are forms.json, verbatim
if jq -e --slurpfile fm "$f" '.forms == $fm[0]' "$kj" >/dev/null; then ok K2 "kit.json forms equal forms.json"; else bad K2 "kit.json forms differ from forms.json"; fi

# K3: counts, slugs, requires, switches, grants, ranges, nothing a kit must not set
p=$(jq -r '
  (if (.plugins | length) == 4 and (.themes | length) == 1 and (.schemas | length) == 2 and (.pages | length) == 16 and (.forms | length) == 3 then empty else "counts" end),
  (if .pages | map(.slug) == ["home","jobs","remote-jobs","companies","post-a-job","post-done","employers","pricing","job-alerts","about","contact","report","posting-terms","candidate-privacy","privacy","cookies"] then empty else "page slugs differ from the brief" end),
  (if .requires == ["forms.autocomplete","kit.forms","plugin.page-sections"] then empty else "requires" end),
  (if .switches == {"homepage":"home"} then empty else "switches" end),
  (if [.plugins[].grant] | all(. == "all") then empty else "a plugin grant is not all" end),
  (if .plugins | map(.name) == ["listings","form-alerts","subscriber-sync","share-buttons"] then empty else "plugin names" end),
  (if (.plugins[0].range | test("^>=0\\.[0-9]+\\.[0-9]+ <1\\.0\\.0$")) and ([.plugins[1:][] | select(.name != "subscriber-sync").range] | all(. == "^0.1")) and (.plugins | map(select(.name == "subscriber-sync").range) == ["^0.2"]) then empty else "plugin ranges" end),
  (if .themes == [{"name":"hinata","range":.themes[0].range,"activate":true}] and (.themes[0].range | test("^>=0\\.[0-9]+\\.[0-9]+ <1\\.0\\.0$")) then empty else "theme" end),
  (if (keys - ["name","version","kit","sdk","title","description","requires","plugins","themes","schemas","forms","pages","menus","switches"]) == [] then empty else "unexpected top-level key (sample entries, settings, theme_settings?)" end),
  (if [.plugins[] | has("settings")] | any then "plugin settings in a kit" else empty end)' "$kj")
[ -z "$p" ] && ok K3 "counts, slugs, requires, switches, grants, ranges" || bad K3 "$p"

# K4: menus as contract section 5, each url a kit page
p=$(jq -r '
  (.pages | map("/" + .slug)) as $paths
  | (if [.menus[] | select(.location == "header") | .items[].label] == ["Jobs","Remote","Companies","Job alerts","Pricing","Employers","Post a job"] then empty else "header labels" end),
    (if [.menus[] | select(.location == "footer") | .items[].label] == ["About","Pricing","Employers","Contact","Report a job","Posting terms","Candidate privacy","Privacy","Cookies"] then empty else "footer labels" end),
    (.menus[].items[] | select(.url as $u | $paths | index($u) | not) | "menu url is no kit page: " + .url)' "$kj")
[ -z "$p" ] && ok K4 "menus: 7 header, 9 footer, every url a kit page" || bad K4 "$p"

# K5: the sections and forms each page holds
p=$(jq -r '
  def types(s): [.pages[] | select(.slug == s) | .blocks[].type];
  def prop(s; t; key): [.pages[] | select(.slug == s) | .blocks[] | select(.type == t) | .props[key]][0];
  def has_body(s; w): [.pages[] | select(.slug == s) | .blocks[] | .props.body? // "" | select(contains(w))] | length > 0;
  (if types("home") | index("search_hero") and index("featured_entries") and index("listing_search") then empty else "home blocks" end),
  (if types("home") | map(select(. == "cta")) | length == 2 then empty else "home needs 2 cta" end),
  (if prop("home"; "search_hero"; "variant") == "jobs" and prop("home"; "search_hero"; "action") == "/jobs" then empty else "home search_hero" end),
  (if prop("home"; "listing_search"; "fixed") == {"status":["open"]} then empty else "home fixed status" end),
  (if prop("jobs"; "listing_search"; "fixed") == {"status":["open"]} then empty else "jobs fixed" end),
  (if prop("remote-jobs"; "listing_search"; "fixed") == {"status":["open"],"workplace":["remote"]} then empty else "remote-jobs fixed" end),
  (if prop("companies"; "entry_list"; "schema") == "company" then empty else "companies entry_list" end),
  (if prop("post-a-job"; "placement_plans"; "kind") == "credits" then empty else "post-a-job credits" end),
  (if prop("post-a-job"; "listing_submit"; "days_attr") == "valid_through" and prop("post-a-job"; "listing_submit"; "fixed") == {"status":"open"} then empty else "post-a-job submit props" end),
  (if [(prop("post-a-job"; "listing_submit"; "fields") // [])[] | select(.attr == "salary_min") | .required] == [true] then empty else "salary_min must be required" end),
  (if [(prop("post-a-job"; "listing_submit"; "fields") // [])[] | select(.kind == "select" and ((.options // []) | length) == 0)] == [] then empty else "listing_submit select without options" end),
  (if prop("employers"; "contributor_dashboard"; "mode") == "dashboard" and ([(prop("employers"; "contributor_dashboard"; "stages") // [])[].id] == ["new","shortlisted","interview","declined","hired"]) then empty else "employers dashboard" end),
  (if prop("employers"; "contributor_dashboard"; "submit_path") == "/post-a-job" then empty else "employers submit_path" end),
  (if prop("pricing"; "placement_plans"; "kind") == "credits" then empty else "pricing credits" end),
  (if ([.pages[] | select(.slug == "jobs" or .slug == "remote-jobs" or .slug == "employers") | .blocks[0] | select(.type == "content" and ((.props.headline // "") | length) > 0)] | length) == 3 then empty else "jobs, remote-jobs and employers open with a headline block" end),
  (if has_body("employers"; "How it works") and has_body("employers"; "/pricing") then empty else "employers pitch, steps and pricing teaser" end),
  (if (prop("jobs"; "listing_search"; "q_fields") // []) | (index("name") and index("text")) then empty else "jobs q_fields must include name and text" end),
  (if types("jobs") | index("featured_entries") then empty else "jobs featured block" end),
  (if prop("post-a-job"; "listing_submit"; "text") | (.step_form != null and .step_preview != null and .cost_note != null) then empty else "post-a-job step and cost text" end),
  (if types("job-alerts") | index("listing_alerts") then empty else "job-alerts block" end),
  (if has_body("contact"; "[form slug=\"contact\"]") then empty else "contact form" end),
  (if has_body("report"; "[form slug=\"listing-report\"]") then empty else "report form" end),
  (if has_body("cookies"; "hmp_listings_sid") then empty else "cookies page names hmp_listings_sid" end),
  (if has_body("candidate-privacy"; "180") and has_body("candidate-privacy"; "7 days") and has_body("candidate-privacy"; "10 minutes") and has_body("candidate-privacy"; "90 days") then empty else "candidate-privacy facts" end),
  (if [.pages[].blocks[].type | select(startswith("ext."))] | length == 0 then empty else "ext. block type" end)' "$kj")
[ -z "$p" ] && ok K5 "page blocks and forms as the contract" || bad K5 "$p"

# K6: the owner marker stays on the pages that need the owner's own text; finished pages carry none
p=$(jq -r '(["about","posting-terms","candidate-privacy","privacy","cookies"][] as $s
  | (.pages[] | select(.slug == $s)) as $pg
  | select([$pg.blocks[].props.body? // ""] | join(" ") | contains("Replace this text with your own.") | not)
  | "no owner marker on " + $s),
  (["companies","post-a-job","post-done","pricing","contact","report","employers","jobs","remote-jobs"][] as $s
  | (.pages[] | select(.slug == $s)) as $pg
  | select([$pg.blocks[].props.body? // ""] | join(" ") | contains("Replace this text with your own."))
  | "placeholder sentence left on " + $s)' "$kj")
[ -z "$p" ] && ok K6 "owner marker on 5 pages, finished copy on the rest" || bad K6 "$p"

# K8: one category list. The Job type enum and the post form options match; the search pages and the home read the live list
p=$(jq -r --slurpfile ls "$ls" '
  ($ls[0].schema.properties.category.enum) as $enum
  | ([.pages[] | select(.slug == "post-a-job") | .blocks[] | select(.type == "listing_submit") | .props.fields[] | select(.attr == "category") | .options[].value]) as $form
  | (if $form == $enum then empty else "post form category options differ from the Job type enum" end),
    (.pages[] | select(.slug == "home" or .slug == "jobs" or .slug == "remote-jobs") as $pg
      | select([$pg.blocks[] | select(.type == "listing_search") | .props.filters[]? | select(.attr == "category" and .options == "auto")] | length == 0)
      | "page " + $pg.slug + " has no auto category filter"),
    (if ([.pages[] | .blocks[] | .props.body? // "" | select(contains("/jobs?f1="))] | length) == 0 then empty else "a page lists category links by hand" end)' "$kj")
[ -z "$p" ] && ok K8 "category list: enum, post form, auto filters on home, jobs and remote jobs" || bad K8 "$p"

# K7: nothing a kit must not carry
if jq -e '[.. | strings | select(test("<script|<svg|\\bselect \\*|\\binsert into\\b"; "i"))] | length == 0' "$kj" >/dev/null; then ok K7 "no script or SQL"; else bad K7 "script or SQL text in kit.json"; fi

# R1: the README setup, the care permissions and the licence
p=""
[ "$(grep '^## ' $d/README.md | tr '\n' '|')" = "## What it creates|## What the owner ticks on the review screen|## Permissions|## After applying|## Data kept|## Updating an existing site|## Apply|" ] \
  || p="README headings differ from the 7 expected sections"
[ "$(awk '/^## After applying/{on=1;next} /^## /{on=0} on && /^[0-9]+\. /' $d/README.md | wc -l)" -eq 8 ] || p="$p"$'\n'"README After applying must hold 8 numbered steps"
cat_line=$(awk '/^## After applying/{on=1;next} /^## /{on=0} on && /^[0-9]+\. / && /Category/ {print NR; exit}' $d/README.md)
rule_line=$(awk '/^## After applying/{on=1;next} /^## /{on=0} on && /^[0-9]+\. / && /Automatic updates/ {print NR; exit}' $d/README.md)
{ [ -n "$cat_line" ] && [ -n "$rule_line" ] && [ "$cat_line" -lt "$rule_line" ]; } || p="$p"$'\n'"README: the Category step must come before the Automatic updates step"
for w in forms.files.link client.key site.scripts "Handle with care"; do
  grep -qF "$w" $d/README.md || p="$p"$'\n'"README must name $w"
done
awk '/^## Data kept/{on=1;next} /^## /{on=0} on' $d/README.md | grep -q '180 days' && awk '/^## Data kept/{on=1;next} /^## /{on=0} on' $d/README.md | grep -q '7 days' \
  || p="$p"$'\n'"README Data kept must mention 180 days and 7 days"
cmp -s kits/directory/LICENSE $d/LICENSE || p="$p"$'\n'"LICENSE differs from kits/directory/LICENSE"
[ -z "$p" ] && ok R1 "README sections, steps, care permissions, licence" || bad R1 "${p#$'\n'}"

# no en or em dash, and no private path, in the contract sources
files=("$d"/*)
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "${files[@]}" >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi
priv="\.p""i/|Goland""Projects|/ho""me/"
if grep -nE "$priv" "${files[@]}" >/dev/null; then bad priv "private path found"; else ok priv "no private path"; fi

exit $((fails > 0))
