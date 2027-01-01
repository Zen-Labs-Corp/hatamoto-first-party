#!/usr/bin/env bash
# check-contract.sh: acceptance A1 to A13 of kits/dealer/CONTRACT.md, listing.schema.json and forms.json.
# Usage: bash kits/dealer/check-contract.sh   (env HATAMOTO_BIN as scripts/check-kit.sh)
# A2 and A3 run the real checkers (scripts/check-kit.sh on a throwaway kit) and need no change when core's rules move.
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=kits/dealer
c=$d/CONTRACT.md
s=$d/listing.schema.json
f=$d/forms.json
L=plugins/listings/CONTRACT.md
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }

# names <file> <section number>: the backticked ids in column 1 of the section's table rows
names() {
  awk -v n="## $2." 'index($0, n) == 1 { on = 1; next } /^## / { on = 0 } on && /^\| / && !/^\| Name / && !/^\|---/' "$1" \
    | cut -d'|' -f2 | grep -o '`[^`]*`' | tr -d '`'
}

# A1: the 8 sections in order, every table row has a known Owner
want=$'## 1. Content type\n## 2. Forms\n## 3. Search props\n## 4. Query keys\n## 5. Listings additions\n## 6. Enquiry kinds\n## 7. Theme names\n## 8. Status values'
p=""
[ "$(grep '^## ' "$c")" = "$want" ] || p="headings differ from the 8 expected sections"
o=$(awk -F'|' '
  /^## / { idx = 0; next }
  /^\| Name / { idx = 0; for (i = 2; i < NF; i++) { h = $i; gsub(/ /, "", h); if (h == "Owner") idx = i } ; next }
  /^\|---/ { next }
  /^\| / && idx { v = $idx; gsub(/ /, "", v); if (v == "") print "empty Owner: " $2; else if (v !~ /^(listings|listings-facets|listings-forms-credit|dealer-kit|site-type-dealer|realty-theme-dealer|none)$/) print "unknown Owner " v ": " $2 }
  /^\| / && !idx { print "no Owner column before row: " $2 }' "$c")
[ -z "$o" ] || p="$p"$'\n'"$o"
[ -z "$p" ] && ok A1 "8 sections in order, every row has a known Owner" || bad A1 "${p#$'\n'}"

# A2 and A3: a throwaway kit through the real checkers
t=kits/dealer-contract-check
trap 'rm -rf "$t"' EXIT
mkdir -p "$t"
jq -n --slurpfile s "$s" --slurpfile f "$f" '{name: "dealer-contract-check", version: "0.0.0", kit: 1, sdk: "^0.33",
  title: "Dealer contract check", description: "Throwaway kit for the dealer contract check.",
  requires: ["forms.autocomplete", "kit.forms"], schemas: $s, forms: $f[0]}' >"$t/kit.json"
out=$(scripts/check-kit.sh "$t" 2>&1 || true)
if grep -Eq '^ok +schema shape' <<<"$out"; then ok A2 "schema shape (scripts/check-kit.sh step 3)"; else bad A2 "$(grep -A3 'schema shape' <<<"$out" || echo "$out")"; fi
if grep -Eq '^ok +kit check' <<<"$out"; then ok A3 "kit check, forms (scripts/check-kit.sh step 2)"; else bad A3 "$(grep -A3 'kit check' <<<"$out" || echo "$out")"; fi
rm -rf "$t"

# A3 extra: limits core does not enforce for this contract
p=$(jq -r '.[] | . as $fm | $fm.slug as $slug
  | ([$fm.fields[] | select(.type == "file") | .validation.max_mb // 10] | add // 0) as $mb
  | (if $mb > 25 then ["\($slug): file fields add up to \($mb) MB"] else [] end)
  + [$fm.fields[] | select(.type == "file" and (.validation.max_mb // null) == null) | "\($slug): file field \(.id) has no max_mb"]
  + (if $fm.settings.no_ip == true and $fm.settings.store_submissions == true and $fm.settings.retention_days == 365 then [] else ["\($slug): settings must be no_ip, store_submissions, 365 days"] end)
  + [$fm.fields[] | select(.name != .id) | "\($slug): field \(.id) name differs from id"]
  + [$fm.fields[] | select(.id | test("birth|dob|income|licence_number")) | "\($slug): forbidden field \(.id)"]
  | .[]' "$f")
[ -z "$p" ] && ok A3x "file limits, form settings, field names" || bad A3x "$p"

# A4: neutral names in the Name column of sections 5 and 6 and in every `reply_` name in their Notes; the owner-confirmed exception is a named allow list
allow='test_drive|part_exchange|reply_test_drive|reply_part_exchange'
p=""
for n in test_drive part_exchange reply_test_drive reply_part_exchange; do
  { names "$c" 5; names "$c" 6; } | grep -qx "$n" || grep -qF "\`$n\`" <(awk '/^## [56]\./ { on = 1; next } /^## / { on = 0 } on' "$c") || p="$p"$'\n'"allowed name $n is not in sections 5 or 6"
done
w=$(awk -F'|' '/^## /{on = ($0 ~ /^## [56]\./)} on && /^\| / && !/^\| Name / && !/^\|---/ { print $2 }' "$c" \
  | sed -E "s/\\b($allow)\\b//g" | grep -iE 'car|vehicle|make|model|mileage|dealer|forecourt|motor|drive|exchange' || true)
r=$(awk '/^## [56]\./ { on = 1; next } /^## / { on = 0 } on' "$c" | grep -o 'reply_[a-z_<>]*' | sort -u | grep -Evx "reply_info|reply_finance|reply_<kind>|reply_(${allow//|/|})" || true)
[ -z "$r" ] || p="$p"$'\n'"unexpected reply_ name: $r"
[ -z "$w" ] || p="$p"$'\n'"dealer word outside the allow list: $w"
[ -z "$p" ] && ok A4 "no dealer word in sections 5 and 6 beyond $allow" || bad A4 "${p#$'\n'}"

# A5: against listings CONTRACT.md: the 15 query keys, listings-owned props, default attrs
p=""
k=$(diff <(names "$c" 4 | sort) <(names "$L" 6 | sort) || true)
[ -z "$k" ] || p="query keys differ from listings section 6:"$'\n'"$k"
[ "$(names "$c" 4 | wc -l)" -eq 15 ] || p="$p"$'\n'"section 4 does not list 15 keys"
while read -r prop; do
  grep -qF "| prop \`$prop\` |" "$L" || p="$p"$'\n'"prop $prop is not in listings section 5"
done < <(awk -F'|' '/^## /{on = ($0 ~ /^## 3\./)} on && /^\| prop / { o = $4; gsub(/ /, "", o); if (o == "listings" && match($2, /`[^`]*`/)) print substr($2, RSTART + 1, RLENGTH - 2) }' "$c" | sort -u)
for a in price status featured; do
  grep -qx "$a" <(names "$L" 12) || p="$p"$'\n'"default attr $a is not in listings section 12"
done
[ -z "$p" ] && ok A5 "15 query keys, listings props and default attrs match listings" || bad A5 "${p#$'\n'}"

# A6: the contract tables equal the JSON files: section 1 against the schema, section 2 against forms.json
p=""
k=$(diff <(names "$c" 1 | sort) <(jq -r '.schema.properties | keys[]' "$s" | sort) || true)
[ -z "$k" ] || p="section 1 names differ from the schema properties:"$'\n'"$k"
k=$(diff <(names "$c" 1) <(jq -r '.schema["x-hm-order"][]' "$s") || true)
[ -z "$k" ] || p="$p"$'\n'"section 1 order differs from x-hm-order:"$'\n'"$k"
jq -e '(. | length) > 0 and map(.slug) == ["listing-enquiry", "listing-finance", "listing-part-exchange", "contact"]' "$f" >/dev/null \
  || p="$p"$'\n'"forms.json must hold exactly the slugs listing-enquiry, listing-finance, listing-part-exchange, contact in order"
[ "$(names "$c" 2 | tr '\n' ' ')" = "listing-enquiry listing-finance listing-part-exchange contact " ] \
  || p="$p"$'\n'"section 2 must list the 4 form slugs in order"
while IFS='|' read -r slug cell; do
  k=$(diff <(grep -o '`[^`]*`' <<<"$cell" | tr -d '`') <(jq -r --arg s "$slug" '.[] | select(.slug == $s) | .fields | sort_by(.position)[].id' "$f") || true)
  [ -z "$k" ] || p="$p"$'\n'"section 2 $slug fields differ from forms.json:"$'\n'"$k"
done < <(awk -F'|' '/^## /{on = ($0 ~ /^## 2\./)} on && /^\| `/ { s = $2; gsub(/[ `]/, "", s); print s "|" $3 }' "$c")
[ -z "$p" ] && ok A6 "contract sections 1 and 2 match the schema and forms.json" || bad A6 "${p#$'\n'}"

k=$d/kit.json
# A7: kit.json inlines the schema and the forms unchanged
if jq -e --slurpfile s "$s" --slurpfile f "$f" '.schemas == $s and .forms == $f[0]' "$k" >/dev/null; then ok A7 "kit.json schemas and forms equal the source files"; else bad A7 "kit.json schemas or forms differ from listing.schema.json or forms.json"; fi

# A8: page props and counts the brief names
p=$(jq -r 'def blk(s; t): [.pages[] | select(.slug == s) | .blocks[] | select(.type == t) | .props];
  (blk("used-cars"; "listing_search")[0] // {}) as $u
  | (if ($u.fixed == null) and ([$u.filters[]?.key] | sort) == ["f1","f2","f3","f4","f5","f6","max","min","type"] and $u.sort.default == "newest" and ([$u.filters[] | select(.key == "f5").options[] | (type == "object" and (.label | test(" miles$")))] | all) and (($u.labels // {}) | has("available") and has("reserved") and has("sold")) then empty else "used-cars listing_search props" end),
  (if blk("recently-sold"; "listing_search")[0].fixed.status == ["sold"] then empty else "recently-sold fixed status" end),
  (if blk("finance"; "payment_estimate")[0] == {"disclosure":"full","price":10000} then empty else "finance payment_estimate props" end),
  (if (.plugins | length) == 6 and (.themes | length) == 1 and (.pages | length) == 19 and (.forms | length) == 4 and ([.menus[].items | length] == [7,9]) and .switches == {"homepage":"home"} then empty else "counts or switches" end),
  (if ([.pages[].blocks[].type] | index("listing_map")) != null then "listing_map block" else empty end)' "$k")
grep -qF 'no finance rate is set' "$k" && p="$p"$'\n'"kit.json still says \"no finance rate is set\""
if [ -z "$p" ]; then ok A8 "page props, counts and switches as the brief"; else bad A8 "$p"; fi

# A9: no placeholder or stub text in kit.json; the legal pages reach a word minimum (tags stripped)
p=$(grep -inE 'Replace this|lorem ipsum|TODO|add (it|them) here|Add the statement|company details' "$k" | cut -c1-100 || true)
[ -z "$p" ] || p="placeholder text: $p"
w=$(jq -r '.pages[] | select(.slug == ("privacy","terms","complaints","cookies","how-we-are-paid")) | .slug as $s
  | ([.blocks[] | select(.type == "content") | .props.body | gsub("<[^>]*>"; " ") | [scan("[A-Za-z0-9]+")] | length] | add // 0) as $n
  | ({"privacy": 250, "terms": 250, "complaints": 150, "cookies": 100, "how-we-are-paid": 100}[$s]) as $min
  | select($n < $min) | "\($s): \($n) words, need \($min)"' "$k")
[ -z "$w" ] || p="$p"$'\n'"$w"
[ -z "$p" ] && ok A9 "no placeholder text, legal pages reach their word minimum" || bad A9 "${p#$'\n'}"

# A10: every page has one h1: search_hero on the home, a hero named like the page on the others, no repeated content headline
p=$(jq -r '.pages[] | . as $pg
  | if .slug == "home" then (if .blocks[0].type == "search_hero" then empty else "home: first block is not search_hero" end)
    else (if .blocks[0].type == "hero" and .blocks[0].props.headline == .name then empty else "\(.slug): first block is not a hero headed \"\(.name)\"" end),
      ([.blocks[1:][] | select(.type == "hero")] | if length > 0 then "\($pg.slug): more than one hero" else empty end),
      (.blocks[] | select(.type == "content" and .props.headline == $pg.name) | "\($pg.slug): content headline repeats the page title")
    end' "$k")
[ -z "$p" ] && ok A10 "one h1 per page, no doubled title" || bad A10 "$p"

# A11: hours and visiting block on contact and home, without clock times
p=$(jq -r '.pages[] | select(.slug == ("contact", "home")) | .slug as $s
  | [.blocks[] | select(.type == "content" and .props.headline == "Opening hours and visiting") | .props.body] as $b
  | if ($b | length) != 1 then "\($s): needs exactly one \"Opening hours and visiting\" block"
    elif ($b[0] | test("[0-9]{1,2}[:.][0-9]{2}|[0-9] ?(am|pm)\\b"; "i")) then "\($s): hours block holds a clock time" else empty end' "$k")
[ -z "$p" ] && ok A11 "hours and visiting block on contact and home, no clock times" || bad A11 "$p"

# A12: version 0.1.4, requires are core feature names, only core's top-level keys, the v1.5.10 requirement is stated
p=""
jq -e '.version == "0.1.4"' "$k" >/dev/null || p="kit.json version is not 0.1.4"
jq -e '(.requires | type == "array") and all(.requires[]; type == "string")' "$k" >/dev/null || p="$p"$'\n'"requires is not an array of strings"
x=$(jq -r 'keys[] | select(. as $key | ["name","version","kit","sdk","title","description","requires","plugins","themes","theme_settings","schemas","forms","pages","menus","switches"] | index($key) | not)' "$k")
[ -z "$x" ] || p="$p"$'\n'"unknown top-level keys: $x"
grep -qF 'Needs Hatamoto v1.5.10 or later' "$d/README.md" || p="$p"$'\n'"README lacks \"Needs Hatamoto v1.5.10 or later\""
awk '/^## 0\.1\.4/ { on = 1; next } /^## / { on = 0 } on' "$d/CHANGELOG.md" | grep -qF 'v1.5.12' || p="$p"$'\n'"CHANGELOG has no 0.1.4 entry naming v1.5.12"
[ -z "$p" ] && ok A12 "version 0.1.4, requires, top-level keys, v1.5.10 stated" || bad A12 "${p#$'\n'}"

# A13: every plugin and theme range accepts later additive minors (>=X.Y.Z <1.0.0), so a new registry minor never refuses the kit
p=$(jq -r '(.plugins[], .themes[]) | select(.range | test("^>=[0-9]+\\.[0-9]+\\.[0-9]+ <1\\.0\\.0$") | not) | "\(.name): range \(.range) is not >=X.Y.Z <1.0.0"' "$k")
jq -e '.plugins[] | select(.name == "appointments") | .range == ">=0.2.0 <1.0.0"' "$k" >/dev/null || p="$p"$'\n'"appointments range is not >=0.2.0 <1.0.0"
[ -z "${p#$'\n'}" ] && ok A13 "plugin and theme ranges accept later minors" || bad A13 "${p#$'\n'}"

# no en or em dash in the contract sources, kit.json and the kit docs
dashfiles=("$c" "$s" "$f" "$d/check-contract.sh" "$k")
for x in README.md CHANGELOG.md; do [ -f "$d/$x" ] && dashfiles+=("$d/$x"); done
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "${dashfiles[@]}" >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi

exit $((fails > 0))
