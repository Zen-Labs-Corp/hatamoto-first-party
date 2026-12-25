#!/usr/bin/env bash
# check-contract.sh: acceptance of kits/conference/kit.json, README.md and CHANGELOG.md: owner ticks, page count,
# version and the setup notes. jq and grep only, no network.
# Usage: bash kits/conference/check-contract.sh
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=kits/conference
kj=$d/kit.json
rd=$d/README.md
cl=$d/CHANGELOG.md
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }

# section <file> <heading>: the lines under "## <heading>" up to the next "## "
section() { awk -v h="## $2" '$0==h{on=1;next} /^## /{on=0} on' "$1"; }

# V1: version 0.1.1 and the newest CHANGELOG entry is ## 0.1.1
p=""
[ "$(jq -r .version $kj)" = 0.1.1 ] || p="$p"$'\n'"kit.json version is $(jq -r .version $kj), want 0.1.1"
[ "$(grep -m1 '^## ' $cl)" = "## 0.1.1" ] || p="$p"$'\n'"first CHANGELOG heading is '$(grep -m1 '^## ' $cl)', want '## 0.1.1'"
[ -z "$p" ] && ok V1 "version 0.1.1 and CHANGELOG entry" || bad V1 "${p#$'\n'}"

# warn: core's warn set (TestWarnSet in core backend/internal/permtext/permtext_test.go, core in .hatamoto-core).
# Core never lets a kit grant these, nor any ui.allow:* (backend/internal/kit/grant.go ownerTick). Re-sync on a core change.
warn=" access.identity builder.island client.key comments.identity comments.moderate entities.filter entities.write.own events.personal forms.files.link http.fetch.any media.private site.scripts "
# ticks: sorted "<plugin>:<perm>" the owner must tick, from plugins/<p>/plugin.json
ticks=$(for pl in $(jq -r '.plugins[].name' $kj); do
	jq -r --arg p "$pl" '(.permissions[]?), ((.ui.allow // [])[] | "ui.allow:" + .) | "\($p):\(.)"' plugins/$pl/plugin.json
done | while IFS=: read -r pl perm rest; do
	f=$perm${rest:+:$rest}
	if [[ "$warn" == *" $f "* || "$f" == ui.allow:* ]]; then echo "$pl:$f"; fi
done | sort)

# P0: the ticks are the seven the README names; a plugin asking for a new care permission fails here until the README does
want=$(printf '%s\n' agenda:site.scripts event-calendar:builder.island event-calendar:http.fetch.any event-tickets:builder.island event-tickets:client.key event-tickets:ui.allow:camera subscriber-sync:events.personal | sort)
[ "$ticks" = "$want" ] && ok P0 "owner ticks are the 7 expected" || bad P0 "owner ticks differ from the 7 expected; got: $(echo $ticks)"

# G1: every plugin grants all
jq -e '[.plugins[].grant] | all(. == "all")' $kj >/dev/null && ok G1 "every plugin has grant all" || bad G1 "a plugin has no grant all"

# T1: the review screen section names every tick as `plugin:permission`
sec=$(section $rd "What the owner ticks on the review screen")
p=""
for t in $ticks; do grep -qF "\`$t\`" <<<"$sec" || p="$p"$'\n'"owner ticks section lacks \`$t\`"; done
[ -z "$p" ] && ok T1 "owner ticks section names all ticks" || bad T1 "${p#$'\n'}"

# T2: both apply lines have a --grant list equal, as a set, to the ticks
p=""
n=$(grep -c '^hatamoto kit apply conference' $rd || true)
[ "$n" = 2 ] || p="$p"$'\n'"README has $n apply lines, want 2"
i=0
while IFS= read -r line; do
	i=$((i + 1))
	got=$(sed -n 's/.*--grant \([^ ]*\).*/\1/p' <<<"$line" | tr ',' '\n' | sort)
	for t in $ticks; do grep -qxF "$t" <<<"$got" || p="$p"$'\n'"README apply line $i --grant lacks $t"; done
	for g in $got; do grep -qxF "$g" <<<"$ticks" || p="$p"$'\n'"README apply line $i --grant has $g, not an owner tick"; done
done < <(grep '^hatamoto kit apply conference' $rd)
[ -z "$p" ] && ok T2 "both apply lines grant exactly the ticks" || bad T2 "${p#$'\n'}"

# T3: each plugin bullet in Permissions names its ticks; "N ticks of your own" agrees with the count
# bullets: each "- `plugin`:" with its wrapped lines joined into one line
bullets=$(section $rd Permissions | awk '/^- `/{if(b)print b; b=$0; next} /^$/{if(b)print b; b=""; next} b{sub(/^ +/,""); b=b" "$0} END{if(b)print b}')
p=""
for pl in $(cut -d: -f1 <<<"$ticks" | sort -u); do
	b=$(grep -F -- "- \`$pl\`:" <<<"$bullets" || true)
	if [ -z "$b" ]; then p="$p"$'\n'"Permissions: no bullet for $pl"; continue; fi
	cnt=0
	for t in $(grep "^$pl:" <<<"$ticks"); do
		cnt=$((cnt + 1))
		grep -qF "${t#*:}" <<<"$b" || p="$p"$'\n'"Permissions: $pl bullet lacks ${t#*:}"
	done
	w=$(grep -oE '(one|two|three|four) ticks? of your own' <<<"$b" | cut -d' ' -f1 || true)
	if [ -n "$w" ]; then
		case $w in one) c=1 ;; two) c=2 ;; three) c=3 ;; four) c=4 ;; esac
		[ "$c" = "$cnt" ] || p="$p"$'\n'"Permissions: $pl says $w ticks, has $cnt"
	fi
done
[ -z "$p" ] && ok T3 "Permissions bullets name their ticks" || bad T3 "${p#$'\n'}"

# N1: every "N pages" in the README and the newest CHANGELOG entry is the page count
pages=$(jq '.pages | length' $kj)
p=""
txt=$(cat $rd; awk '/^## /{n++} n==1' $cl)
for n in $(grep -oE '[0-9]+ pages' <<<"$txt" | cut -d' ' -f1); do
	[ "$n" = "$pages" ] || p="$p"$'\n'"says $n pages, kit has $pages"
done
[ -z "$p" ] && ok N1 "page counts say $pages" || bad N1 "${p#$'\n'}"

# E1: first sign-in note after applying
section $rd "After applying" | grep -qF "Complete your profile" && ok E1 "After applying has the first sign-in note" || bad E1 "After applying lacks the 'Complete your profile' note"

# E2: the existing-site note
sec=$(section $rd "Updating an existing site")
p=""
for w in "Already on this site" Header Footer Home; do grep -qF "$w" <<<"$sec" || p="$p"$'\n'"Updating an existing site lacks '$w'"; done
[ -z "$p" ] && ok E2 "Updating an existing site explains kept menus and Home" || bad E2 "${p#$'\n'}"

# no en or em dash, and no private path, in the kit files
files=("$d"/*.* "$d"/contract/*)
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "${files[@]}" >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi
priv="\.p""i/|Goland""Projects|/ho""me/"
if grep -nE "$priv" "${files[@]}" >/dev/null; then bad priv "private path found"; else ok priv "no private path"; fi

exit $((fails > 0))
