#!/usr/bin/env bash
# check-contract.sh: acceptance of kits/jobs/CONTRACT.md, listing.schema.json, company.schema.json and forms.json.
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
  requires: ["kit.forms"], schemas: [$l[0], $c[0]], forms: $f[0]}' >"$t/kit.json"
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
  [ -e "plugins/listings/migrations/$m" ] && p="$p"$'\n'"migration $m already exists"
  ls plugins/listings/migrations | grep -q "^${m%%_*}_" && p="$p"$'\n'"migration number ${m%%_*} is taken"
done
for a in status featured; do
  grep -qx "$a" <(names "$L" 12) || p="$p"$'\n'"default attr $a is not in listings section 12"
done
[ -z "$p" ] && ok A5 "no new section, key or cookie; sections known; $((n + r)) of 64 routes; migrations 106 and up" || bad A5 "${p#$'\n'}"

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

# no en or em dash, and no private path, in the contract sources
files=("$d"/*)
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "${files[@]}" >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi
priv="\.p""i/|Goland""Projects|/ho""me/"
if grep -nE "$priv" "${files[@]}" >/dev/null; then bad priv "private path found"; else ok priv "no private path"; fi

exit $((fails > 0))
