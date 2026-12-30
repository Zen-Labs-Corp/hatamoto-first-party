#!/usr/bin/env bash
# test-kit-saas.sh - regression guards for kits/saas that check-kit.sh cannot see:
#  - the Changelog type stores its summary as `excerpt` (core builds RSS and Atom item text from `excerpt` or the body, so a `summary` key left the feed items empty)
#  - Waitlist and Book a demo carry an unticked optional `ads_consent` checkbox apart from `product_news`
#  - the README points the ads-conversions consent field at `ads_consent`
set -euo pipefail
root=$(git rev-parse --show-toplevel)
k=$root/kits/saas
python3 - "$k" <<'PY'
import json, sys
d = sys.argv[1]
kit = json.load(open(d + '/kit.json'))
upd = next(s for s in kit['schemas'] if s['slug'] == 'update')['schema']
props = upd['properties']
assert 'excerpt' in props and 'summary' not in props, 'update type must store the summary as excerpt'
assert 'summary' in props['excerpt'].get('x-hm-alias', []), 'excerpt must alias summary'
assert 'excerpt' in upd['required'] and 'excerpt' in upd['x-hm-order'], 'excerpt must be required and ordered'
for f in kit['forms']:
    names = [x['name'] for x in f['fields']]
    if f['slug'] in ('waitlist', 'demo'):
        a = next(x for x in f['fields'] if x['name'] == 'ads_consent')
        assert a['type'] == 'checkbox' and not a.get('required') and 'default' not in a, f['slug'] + ': ads_consent must be an unticked optional checkbox'
        assert 'product_news' in names, f['slug'] + ': product_news stays'
    else:
        assert 'ads_consent' not in names, f['slug'] + ': no ads_consent'
PY
grep -q 'consent field to `ads_consent`' "$k/README.md" || { echo "kits/saas/README.md: step 5 must name ads_consent" >&2; exit 1; }
echo "ok test-kit-saas"
