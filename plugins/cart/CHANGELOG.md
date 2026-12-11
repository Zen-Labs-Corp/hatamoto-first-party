# Changelog

## 0.1.2

- The buy box shows a "Quantity" label on the quantity box.
- Error notices in the buy box, the cart, checkout and the pay step are announced to screen readers; at checkout the tick error also takes focus and unticked boxes are marked as needing a tick. The shared `cart_notice` section is unchanged, so the notices shown when you are sent back to the cart or the cart is empty are not announced.
- The cart's minus, plus and Remove buttons name the item they act on.
- Order steps not reached yet keep full text contrast.
- The Stock and Delivery admin screens name every quantity and rate field.

## 0.1.1

- The product summary is a plain-text box in the editor instead of the rich-text editor.
- Product structured data, the listings feed and builder cards show the summary as plain text, also for summaries saved with HTML before this version.
- Product structured data carries the cart's offer in the shop currency and replaces the generic offer the site adds from the price; with no readable stock there is no offer.

## 0.1.0

- First release.
