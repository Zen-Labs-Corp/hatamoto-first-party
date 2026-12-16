# Changelog

## 0.1.1

- Fix: a long bar message now wraps instead of being cut off with an ellipsis, so it can be read on narrow screens and at 200% zoom. The space reserved at the top or bottom of the page follows the bar's real height.
- Fix: the bar is now the first thing in the page (after the skip link, if the theme has one), so keyboard and screen reader users reach it where it appears instead of after the footer.
- The bar and popup now use the theme's colours, font and corner radius when the theme provides them (including its dark mode), and keep the old navy and white look otherwise.
