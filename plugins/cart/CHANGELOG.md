# Changelog

## 0.2.0 (unreleased)

- Names for the coming cart features are fixed in the contract.
- Delivery rates can be priced by weight or by order value in bands, and the Stock screen flags lines without a weight when a weight rate is in use.
- Local delivery: a rate can be limited to postcode starts and a minimum order. Checkout asks for the postcode when a local rate is offered and hides a rate below its minimum with a hint.
- Tax table: a new owner-only Tax tab holds the rates per country or state, standard and reduced, with shipping taxed or not. New settings `tax_mode` (`flat`, `table` or `stripe`) and `tax_id_collection` (a VAT number field at payment).
- Every Stripe line and the delivery option now say whether prices include tax. With prices that exclude tax and the tax table, the tax is added to the total and shown as a Tax line, on the order page and in the emails.

## 0.1.2

- The buy box shows a "Quantity" label on the quantity box.
- Error notices in the buy box, the cart, checkout and the pay step are announced to screen readers. At checkout the error also takes focus, and when a tick is missing the unticked boxes are marked as needing a tick. The notices shown at checkout when the cart needs changes, or when the cart is empty, are not announced yet.
- The cart's minus, plus and Remove buttons name the item they act on.
- Order steps not reached yet keep full text contrast.
- The Stock and Delivery admin screens name every quantity and rate field.

## 0.1.1

- The product summary is a plain-text box in the editor instead of the rich-text editor.
- Product structured data, the listings feed and builder cards show the summary as plain text, also for summaries saved with HTML before this version.
- Product structured data carries the cart's offer in the shop currency and replaces the generic offer the site adds from the price; with no readable stock there is no offer.

## 0.1.0

- First release.
