# meta-capi

Meta Conversions API: sends a server-side Lead event to Meta for each form submission and, when switched on, a Purchase event for each shop purchase, with hashed contact details, to back up the browser pixel.

Replaces the server-side part of PixelYourSite and Meta pixel for WordPress.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for, including `forms.read`: without it the host delivers no form submissions to the plugin.
2. Open its **Settings** tab and enter the **Pixel ID** and the **Access token** (write-only: stored, never shown again). Set the **Site address** (for example `https://example.com`) so each event carries the page it came from.
3. Optionally limit it to some **Forms** (empty means all), map the **Email**, **Phone** and **Name** field names of your forms, and name a **Consent field**: when set, only submissions where it is checked (`true`, `1`, `yes`, `on`, `y`, `checked`) or, for a checkbox with options, has at least one option chosen are sent.
4. Open the plugin's page and press **Send test event**. Put a test event code from Events Manager > Test events in the settings first; the event then shows up there.

Each stored submission produces one event (`Lead` by default) whose `event_id` is the submission id. Give the browser pixel the same value as its `eventID` and Meta counts the two as one event. A second delivery of the same submission sends nothing.

Matching data is hashed (SHA-256) after cleaning, as Meta asks: email trimmed and lower-cased; phone reduced to digits without leading zeros; first and last name lower-cased without punctuation (the last word of the name field is the last name). **Phone numbers must include the country code**; the plugin does not guess one, and numbers under 7 digits are ignored. A submission with neither a usable email nor phone is not sent.

### Shop purchases

Needs the cart plugin 0.4 or later. Switch on **Send shop purchases** in the settings (off by default) and grant the permissions the plugin asks for; the Events tab of the plugin's page in the admin lists what it receives.

Each paid order produces one `Purchase` event with the order total as the value, the currency, the buyer's hashed email, and an `event_id` equal to the order number (for example `HL-1042`). An order without an email is skipped (`no_contact`). A second delivery of the same order sends nothing.

Only orders whose buyer ticked the cart's newsletter box (`newsletter_consent` in the purchase event) are sent. Any other order is skipped with no request and no delivery row. Switch on the cart's **Newsletter tick** setting (off by default), or no purchase is sent. The tick reads "Send me the newsletter", so your checkout terms must still say the buyer's hashed email goes to Meta.

Orders paid with Stripe test keys are sent too. Switch this on after the shop is live.

#### Deduplicating with a browser pixel through GTM

The pixel and the server event count as one purchase when they carry the same event name and event ID. In Google Tag Manager:

1. Add a Variable named `Order ref`, type Custom JavaScript. It returns the order number only when the order page shows the paid state, and `undefined` otherwise:

   ```js
   function () {
     var h = document.querySelector('h2');
     var m = h && h.textContent.match(/^\s*Order\s+(\S+)\s+·\s+paid/);
     return m ? m[1] : undefined;
   }
   ```

   `document.querySelector('h2')` takes the first `h2` on the page. If your theme has an `h2` before the order block (a header or banner), narrow the selector to the cart block, for example `.your-order-block h2` with your own class or id.

2. Add a Custom HTML tag with the Meta pixel Purchase call, using that variable as the event ID. Replace `ORDER_TOTAL` with the order total as a number in major units (for example `49.90`), read from the page or from your own data layer; the order page does not provide it as a variable. Deduplication matches on the event name and event ID only.

   ```js
   fbq('track', 'Purchase', {value: ORDER_TOTAL, currency: 'GBP'}, {eventID: '{{Order ref}}'});
   ```

3. Fire it on a Page View trigger where Page Path equals `/order` and Page URL contains `new=1`, with the extra condition `Order ref` does not equal `undefined`.

After paying, the buyer lands on `/order?t=…&new=1`, often before the payment is confirmed. Until then the heading reads `Your order`, with no order number, so the variable is `undefined` and the tag does not fire. Slow methods such as bank debit can stay pending for days. The server event is sent when the order is paid, and a pixel Purchase fires only if the buyer opens the page again in the paid state with `new=1` in the URL. The heading reads `Order HL-1042 · paid`; adapt the pattern if your shop shows it differently.

## Permissions

- `forms.read`: the host delivers `form.submitted` only to plugins that hold it.
- `settings`: reads the pixel ID, token and field mapping.
- `http.fetch`: one POST per submission to `graph.facebook.com` (the only entry in `allowed_hosts`).
- `db`: the delivery log table.
- `events.personal`: receives the buyer's email from the cart's purchase event. New in 0.2.0, so the owner confirms it on update.
- `log`: one line for each failed delivery, with a status or error code. Never a field value, a hash or the token.

## Data kept

The table `deliveries` holds, per submission: the submission id, the form, the result (sent, failed or skipped) with a short reason, Meta's answer code and error message, a test flag and the time. Each sent or skipped purchase adds one row (submission id `order:<order number>`, form `cart`), with no email or value. It never holds a field value, a hash or the token. Rows older than 30 days are deleted whenever a new row is added. The admin routes return the newest 200 rows and never the token.

## Build

From the repository root: `scripts/build-plugin.sh plugins/meta-capi`.

## Limits

- The host never passes the visitor's IP address or user agent (or the `fbp` and `fbc` cookies), so matching uses the hashed email and phone (and name) only, and Meta may flag or drop events for the missing user agent. The browser pixel stays the primary path; this adds the server side.
- No retries, queue or backfill: a failed delivery is logged once and not sent again; submissions from before the plugin was set up are not sent.
- The send is synchronous: up to 8 seconds inside the host's 10 second hook limit.
- Forms send only the configured event name; the only other event is `Purchase`, from shop purchases.
- Needs Hatamoto with SDK 0.35 (plugin events); older hosts refuse 0.2.0.
- Purchases, like forms, are sent once without retries. Refunds are not sent.
- No user agent or IP is sent.

## License

Apache-2.0.
