<!-- tenantkit: generated, do not edit -->
# Verification: how to prove an implementation matches the design

Three layers, cheapest first. The kit runs all three on every pull request to the kit; a tenant runs the first two in
its own CI through the kit-owned end-to-end tests, and the third for its own pages when it keeps baselines.

## 1. Static: tokens and contrast

- `tokens.css` in `@hom3lab/tenant-kit-ui` holds every token: the default palette, light and dark, and the fixed
  tokens. The three dark blocks (a dark choice, a resolved dark and the no-JS media block) are identical; a kit test
  holds them equal.
- Contrast: `CONTRAST_PAIRS` is the pair table; every pair passes in both themes (text ≥ 4.5, UI boundaries ≥ 3). The
  kit's tests run it on the default palette, and a tenant's kit-owned `ui/e2e/palette.spec.ts` runs it on the palette
  the tenant's `ui/src/routes/layout.css` resolves to, and fails on an override of a fixed token. The toast pair is
  the one that regresses.
- Lint: no raw colour literals (`#`, `rgb(`, `oklch(`) outside `tokens.css` in the kit's components, and no colour,
  radius, shadow, font or text size stated without a token (no arbitrary `text-[…]`, no `dark:` utility, no inline
  style); no text below 12 px except chart ticks. A tenant's own components follow the same rule.

## 2. Accessibility and layout, per state

For each documented state, in the three layouts (390 px, 980 px with the side nav, 1280 px two-column) and both
themes:

1. axe-core (`wcag2a`, `wcag2aa`, `wcag21aa`, `best-practice`): 0 violations.
2. Every interactive element ≥ 44 × 44 px (the bounding boxes of `a, button, input, select, textarea, summary,
[role=button]`; a checkbox or radio by the row that holds it), text ≥ 12 px.
3. No horizontal scroll at 390 px and at 200 % text (`document.scrollingElement.scrollWidth <= innerWidth`).
4. Accessible names kept: each rename is deliberate, its end-to-end test changes in the same change, and it is listed
   (the kit's README, "Accessible names changed on purpose").
5. The product font is loaded before measuring (a fallback font hides overflow); `tailwind.css` loads Geist.
6. Every form works with JavaScript off, through its page and form action, with the same messages.
7. A tenant with offline screens also shows, and checks as above, each word of `SyncStatus` (with and without
   `deferSignIn`), `SyncSheet` with a waiting entry, a group row, a refused entry, a stuck entry, "Update ready" and the
   unpersisted-storage note, and its Discard confirmation. An `(offline)` screen is checked loaded with the network
   cut, and with JavaScript off for its "This screen needs JavaScript" notice (the no-JS rule of item 6 does not apply
   under the group).

In a generated tenant, `pnpm test:e2e` runs the kit-owned specs that do this for the kit's pages and every sheet and
dialog they open: `a11y.spec.ts` (axe at 390, 980 and 1280 px, light and dark), `targets.spec.ts` (targets, text and
sideways scroll at 390 px), `shell.spec.ts` (the navigation at each width), `theme.spec.ts` (the theme before first
paint, with and without JavaScript), `palette.spec.ts` and the no-js project's `nojs.spec.ts`. A tenant's own pages
get the same checks in its own specs (the `add-screen` skill shows them). The kit's component tests run axe on every
component in both themes.

## 3. Pixel baselines

Six projects, one per variant: `light` and `dark` at 1280 px, `desktop-light` and `desktop-dark` at 980 px,
`phone-light` and `phone-dark` at 390 px, `deviceScaleFactor` 1. Each capture waits for `document.fonts.ready`, moves
the mouse to 0,0, and is taken with animations disabled and the caret hidden.

- **The kit's own baselines**: the reference tenant, generated in the kit's CI from a covering configuration with
  demonstration pages laid over it, compares every state of every kit page with its kit-owned baseline at **zero
  differing pixels**, in one pinned browser build, so the rendering stack is the same everywhere. They are rewritten
  only by hand, with the image diff reviewed.
- **A tenant's baselines**: `pnpm test:visual` compares the tenant's pages with `ui/e2e/visual/__screenshots__/` in
  the six projects; `pnpm test:visual:update` writes them. A tenant's machine and CI may render text a sub-pixel
  apart; update baselines per environment only after reviewing the diff, and never to hide a layout difference.

## 4. Not covered (state this in release notes)

Screen readers (VoiceOver, TalkBack, NVDA), real devices and browsers other than Chromium, motion preferences beyond
reduced motion, the no-JS render path beyond the forms the no-js project drives (verify the rest by hand or with
JavaScript disabled in Playwright), and print rendering in a real printer.

## 5. Running it in a tenant

From the tenant's `ui/`, with Go, Node 24 and pnpm:

```sh
pnpm check
pnpm test:e2e
pnpm test:visual
```

`pnpm test:e2e` starts the API built from the checkout and the built UI with fresh accounts, then runs every
end-to-end test, the kit's included. States are reached by clicking the documented triggers; the failure injectors are
test hooks, not product code.
