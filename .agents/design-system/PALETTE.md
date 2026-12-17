<!-- tenantkit: generated, do not edit -->
# Palette: the only per-tenant input

A tenant restyles the kit by its palette and nothing else (the kit's specification, §6.6: "Palette is the only
per-tenant input"). The palette is the 22 colour tokens in `PALETTE_TOKENS` (type `PaletteToken`), each with
a light and a dark value. Every other token (`FIXED_TOKENS`: radii, sizes, type, shadows, fonts) and every component
class is the kit's, the same in every tenant, so the rules of `DESIGN.md` and `COMPONENTS.md` hold whatever the
palette.

## 1. Where a tenant writes it

In its own `ui/src/routes/layout.css`, after the two imports, which the kit writes once and never touches again.
A dark value goes in all three dark blocks: the first serves an explicit dark choice, the second `auto` once the theme
script has resolved it, the third `auto` without JavaScript.

```css
@import 'tailwindcss';
@import '@hom3lab/tenant-kit-ui/tailwind.css';

:root {
	--primary: oklch(0.53 0.17 38);
	--primary-ink: oklch(0.42 0.12 38);
}
:root[data-theme='dark'] {
	--primary: oklch(0.78 0.13 55);
	--primary-ink: oklch(0.84 0.11 55);
}
:root[data-resolved='dark'] {
	--primary: oklch(0.78 0.13 55);
	--primary-ink: oklch(0.84 0.11 55);
}
@media (prefers-color-scheme: dark) {
	:root:not([data-theme='light']) {
		--primary: oklch(0.78 0.13 55);
		--primary-ink: oklch(0.84 0.11 55);
	}
}
```

A token left out keeps the default below. Colours are written once, here: components never state one (`DESIGN.md`
§7; `VERIFICATION.md` §1).

## 2. The contrast pairs

Every pair in `CONTRAST_PAIRS` passes in both themes: text 4.5:1, a control's border and the focus ring 3:1
(`contrastRatio` measures one pair from sRGB channels, `Srgb`). The toast is drawn inverted, on `--foreground`, so
`--toast-link` is checked there and flips between the themes on purpose. A tenant's kit-owned `ui/e2e/palette.spec.ts`
measures the palette its `layout.css` resolves to in a browser, in light and dark, and fails naming the token: on a
pair under its minimum, on a palette token that is not a colour, and on any fixed token that differs from the kit's.
`pnpm test:e2e` runs it.

| Pair                                          | At least | Light | Dark  |
| --------------------------------------------- | -------- | ----- | ----- |
| `--foreground` on `--background`              | 4.5      | 19.79 | 18.96 |
| `--primary-foreground` on `--primary`         | 4.5      | 17.16 | 14.22 |
| `--muted-foreground` on `--background`        | 4.5      | 5.51  | 7.63  |
| `--destructive` on `--background`             | 4.5      | 5.85  | 6.89  |
| `--destructive-foreground` on `--destructive` | 4.5      | 5.61  | 6.89  |
| `--card-foreground` on `--card`               | 4.5      | 19.79 | 17.16 |
| `--muted-foreground` on `--card`              | 4.5      | 5.51  | 6.91  |
| `--muted-foreground` on `--muted`             | 4.5      | 5.05  | 5.83  |
| `--secondary-foreground` on `--secondary`     | 4.5      | 16.42 | 14.48 |
| `--accent-foreground` on `--accent`           | 4.5      | 16.42 | 14.48 |
| `--popover-foreground` on `--popover`         | 4.5      | 19.79 | 17.16 |
| `--destructive` on `--card`                   | 4.5      | 5.85  | 6.24  |
| `--input` on `--background`                   | 3        | 3.23  | 3.30  |
| `--ring` on `--background`                    | 3        | 7.44  | 7.63  |
| `--ring` on `--card`                          | 3        | 7.44  | 6.91  |
| `--ring` on `--popover`                       | 3        | 7.44  | 6.91  |
| `--toast-link` on `--foreground`              | 4.5      | 15.72 | 17.16 |
| `--primary-ink` on `--background`             | 4.5      | 17.91 | 18.96 |
| `--primary-ink` on `--accent`                 | 4.5      | 16.42 | 14.48 |
| `--primary` on `--background`                 | 4.5      | 17.91 | 15.72 |
| `--primary` on `--card`                       | 4.5      | 17.91 | 14.22 |

The light and dark columns are the default palette's ratios. A colour a tenant adds of its own (a category's hue,
`COMPONENTS.md` §11) is checked against the surfaces it is drawn on in the same way.

## 3. The default palette

The kit's default is neutral: the v1.1 values of the colour tokens, with `--primary-ink` and `--toast-link` derived
from them. A tenant that writes no palette gets it.

| Token                      | Light                | Dark                        | Role                                                           |
| -------------------------- | -------------------- | --------------------------- | -------------------------------------------------------------- |
| `--background`             | `oklch(1 0 0)`       | `oklch(0.145 0 0)`          | The page                                                       |
| `--foreground`             | `oklch(0.145 0 0)`   | `oklch(0.985 0 0)`          | Text on the page; the toast's surface                          |
| `--card`                   | `oklch(1 0 0)`       | `oklch(0.205 0 0)`          | Cards, sheets, the side nav and tab bar                        |
| `--card-foreground`        | `oklch(0.145 0 0)`   | `oklch(0.985 0 0)`          | Text on cards                                                  |
| `--popover`                | `oklch(1 0 0)`       | `oklch(0.205 0 0)`          | Dialogs and menus                                              |
| `--popover-foreground`     | `oklch(0.145 0 0)`   | `oklch(0.985 0 0)`          | Text on them                                                   |
| `--primary`                | `oklch(0.205 0 0)`   | `oklch(0.922 0 0)`          | The main action; text in `--primary` on the page and on cards  |
| `--primary-foreground`     | `oklch(0.985 0 0)`   | `oklch(0.205 0 0)`          | Text on the main action                                        |
| `--secondary`              | `oklch(0.97 0 0)`    | `oklch(0.269 0 0)`          | v1.1 secondary surfaces                                        |
| `--secondary-foreground`   | `oklch(0.205 0 0)`   | `oklch(0.985 0 0)`          | Text on them                                                   |
| `--muted`                  | `oklch(0.97 0 0)`    | `oklch(0.269 0 0)`          | Quiet surfaces: the tabs' track, a progress track              |
| `--muted-foreground`       | `oklch(0.52 0 0)`    | `oklch(0.708 0 0)`          | Hints, descriptions, table headers                             |
| `--accent`                 | `oklch(0.97 0 0)`    | `oklch(0.269 0 0)`          | Hover, a pressed chip, a selected row                          |
| `--accent-foreground`      | `oklch(0.205 0 0)`   | `oklch(0.985 0 0)`          | Text on them                                                   |
| `--destructive`            | `oklch(0.53 0.2 27)` | `oklch(0.704 0.191 22.216)` | Errors and destructive actions                                 |
| `--destructive-foreground` | `oklch(0.985 0 0)`   | `oklch(0.145 0 0)`          | Text on a destructive fill                                     |
| `--border`                 | `oklch(0.922 0 0)`   | `oklch(0.3 0 0)`            | Borders and dividers                                           |
| `--input`                  | `oklch(0.65 0 0)`    | `oklch(0.5 0 0)`            | Form control borders                                           |
| `--ring`                   | `oklch(0.45 0 0)`    | `oklch(0.708 0 0)`          | The focus outline                                              |
| `--overlay`                | `oklch(0 0 0 / 50%)` | `oklch(0 0 0 / 70%)`        | The backdrop behind a sheet or dialog                          |
| `--primary-ink`            | `oklch(0.205 0 0)`   | `oklch(0.985 0 0)`          | Text on `--accent` and on the page: soft links, pressed states |
| `--toast-link`             | `oklch(0.922 0 0)`   | `oklch(0.205 0 0)`          | A toast's action, on the toast's inverted surface              |
