<!-- tenantkit: generated, do not edit -->
# Components: contract and mapping

Each entry gives the component `@hom3lab/tenant-kit-ui` exports, its exact dimensions, states, accessibility and
markup contract. Values are tokens (`PALETTE.md` lists the palette, the kit-ui README the fixed tokens); the numbers
in px are the design's, not suggestions. A tenant imports the components and never copies or wraps them; a change to
one is made in the kit, upstream.

```ts
import { Button, Field, Input, Sheet, FormSheet } from '@hom3lab/tenant-kit-ui';
```

Rules that apply to every component:

1. Target ≥ 44 px (control 48). `box-sizing: border-box` so the border counts inside the size.
2. Colour comes from tokens only. No raw hex, no `oklch()` literals in components (the kit's lint test).
3. Accessible names are stable (they are the e2e selectors) and never rely on colour or an icon alone.
4. Native elements stay native (`input`, `select`, `textarea`, `details`, `a`, `form`), styled by the control layer,
   so the page works without JS.

A compound component is a namespace of parts (`Alert`, `AlertDialog`, `Card`, `Collapsible`, `Dialog`, `RadioGroup`,
`Sheet`, `Table`, `Tabs`, `ToggleGroup`: `Card.Root`, `Card.Title`, …); the others are single components.

---

## 1. Button

`Button` renders a `button`, or an `a` when given `href`; `buttonVariants` gives the same classes to another element.
Its types are `ButtonProps`, `ButtonVariant` and `ButtonSize`.

| Variant                 | Look                                                      | Use                                                   |
| ----------------------- | --------------------------------------------------------- | ----------------------------------------------------- |
| `default` (primary)     | `--primary` fill, `--primary-foreground` text             | the one main action per screen or sheet               |
| `outline` (secondary)   | `--card` fill, 1 px `--border`                            | every other action                                    |
| `destructive` (confirm) | `--card` fill, **1.5 px** `--destructive` border and text | only the second step of a destructive action          |
| `ghost`                 | no fill, `--primary` text, underline on hover             | inline text actions ("Older", "Show more")            |
| `toast`                 | text only, `--toast-link`, 44 px                          | action inside a toast                                 |
| `secondary` (kit, v1.1) | the `outline` look                                        | kept so v1.1 pages compile; prefer `outline`          |
| `link` (kit, v1.1)      | `--primary-ink` text, underline on hover                  | an inline link drawn as a button; prefer a plain link |

| Size                                           | Height  | Radius | Text     |
| ---------------------------------------------- | ------- | ------ | -------- |
| `default`                                      | 48      | 12     | 15 / 600 |
| `lg` (sheet Done/Save and Cancel)              | 56      | 14     | 16 / 600 |
| `xl` (standalone pages: sign in, set password) | 52      | 12     | 15 / 600 |
| `icon` (repeated row actions)                  | 48 × 48 | 12     | –        |
| `sm` (kit, v1.1)                               | 48      | 12     | 15 / 600 |

_(kit owner decision, 2026-12-09: keep every v1.1 name and default (Button `default`, `secondary`, `link`, `sm` at
48 px height) and restyle them inside the design system; this file records them as the kit's additions. Looks follow
the design system; only the kit's API is wider.)_ The source's Button defaults to `outline`; the kit's to `default`,
so a v1.1 page keeps its primary button. The source's "Do not add a `sm` size. A smaller button breaks the 44 px floor"
holds in its intent: `sm` is narrower (12 px side padding), never lower. An icon button (`size="icon"`, `outline`) has a
stable `aria-label` and a `title`.

States: hover = the fill at 90 % (primary) or `--accent` fill (outline); active = same as hover; focus = global ring;
disabled = `opacity: .5` (on a link, `aria-disabled`), still readable (never below 3:1 for the label); busy = label
stays, `aria-busy="true"`, `disabled`, no spinner replacing the label (the label is the name). Icons are 16-20 px,
`aria-hidden`.

## 2. Input, Select, Textarea, Label, field message

| Part                  | Spec                                                                                                                                                                                                                   |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Input` (native)      | `min-height: 48px` (44 for narrow inline fields), `padding: 0 12px`, radius **8**, 1 px `--input`, `--background` fill, **16 px** text, line-height 1.4, shadow `0 1px 2px rgb(0 0 0 / .05)`; every type but `file`    |
| Select (native)       | the same box; it hides the native arrow, `padding-right: 36px`, 16 px chevron at `right: 12px`. The kit ships no select component (its first user brings one); prefer `RadioGroup` rows for a single choice in a sheet |
| Focus (form controls) | border `--primary` + `0 0 0 3px` ring of `--primary` at 32 %; no outline. Buttons, links, chips use the 2 px outline instead                                                                                           |
| `Textarea`            | same box, `min-height: 96px`, `padding: 12px`, vertical resize only                                                                                                                                                    |
| `Label`               | 13.5 / 600, 6 px above the control, always visible (placeholder is never the label)                                                                                                                                    |
| Hint                  | 12.5 / 400 `--muted-foreground`, below the control, linked with `aria-describedby`                                                                                                                                     |
| Field message         | 12.5 / **600**, `--destructive`, below the control, words that state the rule, linked with `aria-describedby`; no icon-only or colour-only signal                                                                      |
| Invalid               | `aria-invalid="true"` → border `--destructive`; the message is the signal                                                                                                                                              |

`Field` draws a label, a hint and a message around one control: it takes `label`, `hint` and `error`, and hands its
content snippet the `FieldControl` attributes (`id`, `aria-describedby`, `aria-invalid`) to spread on the control.
`FormErrorSummary` takes `errors` (`FormError[]`: `field`, `message`): an alert, "Check the fields with a message.",
that takes focus and links each error to its field.

Forms use `novalidate`; the app's messages replace browser bubbles. Dates use `<input type="date">`, numbers
`inputmode="decimal"` (keep `type="text"` so locales with commas work). Autocomplete tokens are set on auth fields
(`username`, `new-password`, `current-password`). The `add-screen` skill shows a `Field` around an `Input` in a form
page.

## 3. Checkbox, RadioGroup, Switch

- **`Checkbox`**: a native `input[type=checkbox]`: 20 × 20 box, radius 4, 1 px `--input` border, `--background` fill;
  checked = `--primary` fill and border with a 14 px check. Given content, it renders the whole ≥ 44 px row as its
  label, the label being part of the hit area; without, the bare box for a row the caller draws. `indeterminate`
  binds.
- **`RadioGroup`** (single choice in a sheet: theme, role, source): `RadioGroup.Root` is a `fieldset` with a
  `legend` (13.5 px muted) and the radios' `name`; each `RadioGroup.Item` is a `label` row, min-height 60, radius 12,
  padding `8 12`, gap 12, 1 px `--border` on `--card`; radio 20 px (border as the checkbox, checked = `--primary`
  border and a 10 px `--primary` dot); text 15/600 + an optional one-line `description` 13.5 / 1.4 muted. Selected row =
  `--accent` fill + `--primary` border. The whole row is the target; the arrow keys move the choice; the form posts
  `name=value` without JS.
- **`Switch`**: used for one thing (a module on/off). A 44 × 44 target around a 24 px track, with visible state words
  ("On"/"Off") next to it; never the only signal. Without JS it is a checkbox in a form.

## 4. ToggleGroup chip (filters and multi-select)

`ToggleGroup.Root` with `type="multiple"`: each `ToggleGroup.Item` is a 44 px high chip, radius 8, 1 px `--border`,
`--card` fill, 14/500 text, `padding: 0 14px`, gap 6 inside, 8 between chips (wraps); optional 16 px leading icon.
Pressed: `--accent` fill, 1 px `--primary` border, 600 weight, plus a 14 px check **before** the label (the check makes
it non-colour-only). `aria-pressed` on each item. `Toggle` is one such chip on its own (`pressed` binds). Without JS:
each chip is a `label` around a visible checkbox in a GET form. A chip that is a link (a GET filter's choices, one of
them current) takes the same look from `toggleVariants({ pressed })`, `toggleClass` being the chip unpressed: mark the
current one with `aria-current` and the leading check.

Single-choice segmented controls use `Tabs` (section 7), not ToggleGroup.

## 5. Card and Collapsible (grouped card)

| Part                                 | Spec                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Card.Root`                          | `--card` fill, 1 px `--border`, no shadow, padding 12-14, content gap 10-12; radius by role, `tier` (`Card.CardTier`): `item` 12 for item cards in dense lists, `summary` 14 for summary and row cards, `section` 16 (the default) for form, settings, section and empty-state cards; an emphasised card (a running timer) uses a 1.5 px `--primary` border; an empty-state card uses a 1 px **dashed** `--border`, padding 22, and holds a chip, a 17/600 line, a 13.5 muted line and the add action |
| Card parts                           | `Card.Header`, `Card.Title` (`level` sets its heading level), `Card.Description`, `Card.Content`, `Card.Footer`                                                                                                                                                                                                                                                                                                                                                                                       |
| Row (inside a card or a list)        | min-height 56 (60 with detail line), hairline between rows (1 px `--border`, `Separator`), tile + text left, time or action right                                                                                                                                                                                                                                                                                                                                                                     |
| `Collapsible.Root` (disclosure card) | native `details/summary`; the `details` is a card (1 px border, radius 14, padding `0 14`); `Collapsible.Trigger` is the summary, ≥ 52 px, chevron 16 px at the end rotating 180° when open (transition only when `prefers-reduced-motion: no-preference`); `Collapsible.Content` holds the rest; `open` binds, and the current group is open by default. A bare `details` with 13 px text is used for help and reference notes                                                                       |
| Empty                                | one sentence + the add action inside the same card                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

`Separator` is the hairline: 1 px `--border`, horizontal or vertical, decorative unless told otherwise.

## 6. Badge

`Badge`: 12 / 600, `padding: 3px 8px`, radius 99, 1 px `--border`, `--muted-foreground` text on `--card`; height 24. It
never carries a status colour: state is in the words ("Done", "Due", "Disabled"). Its v1.1 variants (`BadgeVariant`:
`default`, `secondary`, `outline`, `destructive`; `badgeVariants`) are kept and all draw this. A category's identity
uses the category chip (section 11), not the badge.

## 7. Tabs (segmented control)

Segmented control: `Tabs.List` is a track of `--muted`, padding 4, gap 4, radius 12 (52 px high overall). Each
`Tabs.Trigger`: `flex: 1`, min-height 44, radius 10, 14/600, no border. Selected: `--card` fill, `--foreground` text,
a small shadow. Unselected: transparent fill, `--muted-foreground`. `Tabs.Root` holds the value and `Tabs.Content` each
panel. The kit's Tabs switch panels with JavaScript; a choice that must work without it is a set of links
(`?measure=weight`) drawn the same way, with `aria-current="page"` on the selected one, and Tabs only enhance it. A unit
selector is a different control: two or three 44 px segments, radius 10, 1 px `--border`, selected = `--accent` +
1.5 px `--primary` (`ToggleGroup` with a single value, or radios).

## 8. Alert, status, Toast

| Kind                  | Markup                                                    | Spec                                                                                                                                                                                                                                                                                                                              |
| --------------------- | --------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Alert (error)         | `Alert.Root` with `variant="destructive"`: `role="alert"` | 1.5 px solid `--foreground` border, `--background` fill, radius 12, 13.5 px text / 1.5, bold lead (`Alert.Title`, "Couldn't save."), `Alert.Description`, padding `10 12`                                                                                                                                                         |
| Status / notice       | `Alert.Root` (`default`): `role="status"`                 | 1 px `--border`, `--background` fill, radius 12, 13.5 px, padding `10 12`; for neutral outcomes and notices; pass `role="alert"` when it must be read at once                                                                                                                                                                     |
| Toast (svelte-sonner) | `role="status"`; `role="alert"` for a failure             | inverse surface (`--foreground` fill, `--background` text), radius 12, 14 px, menu shadow; inset 12 px left and right, `bottom: 84px` in both layouts (clears the phone tab bar); **6 s**, or **9 s** for a failure that offers "Try again" (`toast.failure(message, { retry })`); actions via the `toast` Button variant (44 px) |

`Alert.alertVariants` and `Alert.AlertVariant` give the two looks to another element. `Toaster` is mounted once (the
shell mounts it); `toast` is svelte-sonner's, with `failure` added. A toast takes pointer events even while a sheet or
dialog holds the page (whose content then takes none), so its Undo can be tapped over an open sheet; the page behind
stays out of reach. `--toast-link` flips between themes on purpose; do not substitute `--primary`. `Spinner` is a labelled status (`label`, "Loading" by default) for a wait that has no
button to carry `aria-busy`.

## 9. Sheet (bottom drawer)

`Sheet.Root`, `Sheet.Trigger`, `Sheet.Close`, `Sheet.Content` (`side`, `Sheet.SheetSide`: `bottom`, the design
system's sheet, or `right`, a full-height panel for a wide screen), `Sheet.Header`, `Sheet.Title`, `Sheet.Description`,
`Sheet.Footer`. Dialog semantics: focus trap, Escape, overlay click, focus return.

| Part    | Spec                                                                                                                                                         |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Overlay | `--overlay`                                                                                                                                                  |
| Panel   | `--card`, max width 480 centred, `max-height: 92dvh`, scroll inside, radius `20 20 0 0`, shadow sheet, padding `10 16 20` + `env(safe-area-inset-bottom)`    |
| Handle  | 36 × 4, radius 2, `--border`, decorative (`aria-hidden`); dragging, if added, is an enhancement with a visible Close button as the equivalent                |
| Title   | `Sheet.Title` 18 / 600, wraps                                                                                                                                |
| Close   | 44+ px icon button, name "Close", top-right                                                                                                                  |
| Footer  | `Sheet.Footer`: Done/Save (56, primary) and Cancel (56, outline) side by side, equal width, while each has 150 px (from a 340 px screen); stacked below that |

Opening moves focus to the first field (or the title when no field). The trigger keeps its name. A failed save keeps
the sheet open with an Alert at the top of the content.

### Sheet-first routing

Add/Edit links are real `<a href="/…/new" data-drawer="Title">`. SvelteKit: shallow routing (`preloadData(href)`
then `pushState(href, { … })`; render the loaded page component inside a `FormSheet` while `page.state` holds it;
Back or Close calls `history.back()`), with the plain route serving direct visits and no-JS. The inner page is rendered
in embed mode (no header, tabs, back link, title or subject line). The kit's parts for it are in `PATTERNS.md` P1:
`DrawerHost` with `drawerRoutes` in the shell, `FormSheet`, `FormFrame`, `FormCancel`, `savedAs`, `failedSave`,
`isEmbed` and `closeDrawer`. Focus (a11y): an open sheet moves focus inside it as a dialog does, to its first field, and
returns it to the link when it closes. An Edit link for one field of a settings row names that field with
`data-drawer-focus="<field name>"` (`FormSheet`'s `initialFocus`), so the sheet opens on it rather than on the form's
first field; a name no field has falls back to the dialog's own focus.

## 10. Navigation components

| Component              | Spec                                                                                                                                                                                                                                                                                                                                                           |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Tab bar (phone)        | `role="navigation"` "Primary", up to three `primary` entries then More, min-height 52, 22 px icon over a 12/600 label, gap 2, `--card` fill, top 1 px border, padding `6 6 10` + safe area; current = `--primary` text + `aria-current="page"`, others `--muted-foreground`                                                                                    |
| Side nav (≥ 768)       | outer width 225 (200 content + padding `20 12` + 1 px right border), `--card` fill, gap 4; brand line 16/700 on top; items min-height 44, radius 10, padding `0 10`, gap 10, icon 18 + 14/600 label; current item = `--background` fill + `--primary` text + `aria-current="page"`; a hairline after the primary entries, then the More entries, Sign out last |
| Header                 | 48 px row: the app name, or the tenant's own control (a subject switcher: secondary button with an initial circle 28, name 15/600 one line ellipsis, chevron), icon buttons 48, a role badge                                                                                                                                                                   |
| Subject switcher sheet | rows 64 px: initial 36, name wraps, its facts muted, check + `aria-current="true"` on the current subject                                                                                                                                                                                                                                                      |
| More sheet             | list rows 56 px: icon 20, label, one-line note; entries from the single nav model                                                                                                                                                                                                                                                                              |

`AppShell` draws all of these but the switcher. With `entries` (`NavEntry[]`: `href`, `label`, `icon`, `primary`,
`note`, `match`) it is the design system's shell; `navModel(entries, pathname)` returns its tabs, More list and side
list, the current entry marked. An entry is current at or under its `href`, or at or under one of its `match` patterns
(v1.4.2): paths whose lone `*` segment stands for exactly one path segment, the rest literal, for an entry whose page
lives elsewhere, such as a Charts tab (`href: '/charts'`) for `/subjects/<id>/charts` with
`match: ['/subjects/*/charts']`. A
pattern starts with `/`, has no empty segment and no `**`; `navModel` refuses any other. Where several entries match,
the one covering the longest part of the path is current, the earlier entry on a tie. Its other props: `appName`, `homeHref`, `header` (the header row's left), `actions` (its right),
`drawer` (a `DrawerRoutes` for its `DrawerHost`), `theme`, `signOutAction` (where Sign out posts) and `onSignOut`. v1.1's
`user` and `nav` (a header with an account menu) still work without `entries`. It mounts `Toaster` and `ThemeSheet`.

`PageHeader` is a page's title line (DESIGN §3.3): `title` (the `h1`), `description`, `actions` (a snippet beside it),
`back` (`{ href, label }`, the "‹ {label}" link above it) and `rule` (the hairline of an account page).

## 11. Category chip and avatar

Not kit components: a tenant draws them from tokens when it has categories. Category chip: 38 × 38 by default (36 in
dense home lists, 40 on running cards in a history, 44 on running cards on home), radius 12, centred icon 18 (20 on
running cards), fill and text from the category's own hue tokens, which a tenant defines beside its palette and checks
for contrast like any pair. The chip is decorative: the row's text names the category. Avatar initial: 28-36 px
circle, `--accent` fill, `--primary-ink` 600 text, decorative.

## 12. Charts

Not kit components. SVG with `role="img"` and a text summary + a "Chart data" `Collapsible` holding a real table (the
accessible equivalent). Marks use a category's colour; reference bands use `--border` and `--muted-foreground`; ticks
11 px; no tooltips required to read a value. Empty and single-point charts show a sentence instead of an empty plot.
The [measurement] chart (owner decision 2026-12-02) adds [age]-axis zoom with three icon-button controls and a shared
tooltip whose values are all also in the Chart data table. The generic rule: zoom is three 48 px icon buttons, and a
tooltip shows nothing the table lacks.

## 13. Print (PDF export)

Not kit components. A4, 12 mm margins, a print font (the source uses Noto Sans), greyscale, fixed light, no theme,
11 pt body. Page breaks avoid splitting a table row. The export flow is `PATTERNS.md` P12.

## 14. Dialog and AlertDialog

`Dialog.Root`, `Dialog.Trigger`, `Dialog.Close`, `Dialog.Content` (with a 48 px Close button; `closeLabel`, "Close" by
default), `Dialog.Header`, `Dialog.Title`, `Dialog.Description`, `Dialog.Footer`: a centred dialog for what is not a
form page, on `--popover` over `--overlay`. Prefer a `Sheet` for forms.

`AlertDialog.Root`, `AlertDialog.Trigger`, `AlertDialog.Content`, `AlertDialog.Header`, `AlertDialog.Title`,
`AlertDialog.Description`, `AlertDialog.Footer`, `AlertDialog.Action` and `AlertDialog.Cancel` (each takes a Button
`variant` and `size`; Cancel is `outline`): the confirm of an irreversible action (`PATTERNS.md` P2), named by its
title, the consequence sentence first, the action keeping the trigger's word.

## 15. Table

`Table.Root` (`label` names the scrolling region, which takes focus so a keyboard can scroll it), `Table.Caption`,
`Table.Header`, `Table.Body`, `Table.Row`, `Table.Head`, `Table.Cell`. Rows have a hairline; a row's first cell may be
a `Table.Head` with `scope="row"`; names wrap anywhere. A table is for comparing records; a list of things to act on is
rows in a card (section 5).

## 16. Progress

`Progress`: a native `progress`, 8 px track, radius full, `--muted` track, `--primary` bar, no transition; `value`
`null` is indeterminate. Name it (`aria-label` or a label) and show its value in words in the row above. Another bar
colour, such as a domain colour of the app's, comes from a class of the app's that sets `--progress-indicator` to a
token (`.goal { --progress-indicator: var(--goal); }`, then `<Progress class="goal" …>`); never a raw colour, and
the bar keeps 3:1 against the track.

## 17. Screens

Each screen renders from its props and reports what the person did through callbacks; every form it renders is a real
`<form method="POST">` that also works without JS. Props and callbacks are in the kit-ui README.

| Screen               | Props type                | What it is                                                                                                                                                                                                    |
| -------------------- | ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `LoginScreen`        | `LoginScreenProps`        | Sign in, a page outside the shell: password form (52 px primary), single sign-on, or both                                                                                                                     |
| `AccountScreen`      | `AccountScreenProps`      | Account: who you are, Change password, and `SsoSection` with `SsoOutcome`                                                                                                                                     |
| `UsersScreen`        | `UsersScreenProps`        | Users: Add user and Reset password (links to form pages, or its own sheets), roles in a sheet, and for a single sign-on user Change single sign-on (a link to its form page) and Unlink with an `AlertDialog` |
| `RolesScreen`        | `RolesScreenProps`        | Roles and their permissions, read-only, a `Collapsible` per role                                                                                                                                              |
| `AccessTokensScreen` | `AccessTokensScreenProps` | Access tokens: New token (a link to its form page, or its own form), Revoke with an `AlertDialog`                                                                                                             |

`SsoSection` (`SsoSectionProps`) is AccountScreen's single sign-on section: Link single sign-on, which posts to
`ssoLinkAction` without JS. `SsoOutcome` shows how linking went (`ssoLinked`, `ssoLinkError`).

## 18. Theme, palette and helpers

| Export                                           | What it is                                                                                       |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------ |
| `THEMES`, `Theme`                                | `light`, `dark`, `auto`, and their type                                                          |
| `THEME_COOKIE`                                   | `tenantkit_theme`                                                                                |
| `readTheme(cookieHeader)`, `parseTheme(value)`   | the theme a cookie header or a value names; anything else is `auto`                              |
| `setTheme(theme)`, `getTheme()`                  | in the browser: store the choice (cookie and `localStorage`) and apply it; read it back          |
| `themeCookie(theme, secure)`                     | the cookie string `setTheme` writes                                                              |
| `resolvedTheme()`                                | in the browser: `light` or `dark`, what the page shows                                           |
| `THEME_RESOLVE_SCRIPT`                           | the inline script that sets `data-resolved` before first paint (DESIGN §7)                       |
| `ThemeSheet`                                     | Change theme: a `RadioGroup` of Light, Dark and Auto in a sheet (`open` binds; `PATTERNS.md` P8) |
| `PALETTE_TOKENS`, `PaletteToken`, `FIXED_TOKENS` | the tokens a tenant may override, and those it may not (`PALETTE.md`)                            |
| `CONTRAST_PAIRS`, `contrastRatio`, `Srgb`        | the pairs a palette keeps, and WCAG 2's ratio of two sRGB colours                                |
| `cn`                                             | class-name merging for Tailwind                                                                  |

## 19. SyncStatus

`SyncStatus` (`status`, `href`, `deferSignIn`): the outbox's state of a tenant with offline screens, in the shell
header (`DESIGN.md` §8.7). It is a link, drawn as the outline `Button` (48 px), with an icon and one word, never colour
alone; `status` is the offline library's `status` store value, and `href` is the sync page that opens `SyncSheet`
(`PATTERNS.md` P15).

| Word                  | When                                                       | Icon      |
| --------------------- | ---------------------------------------------------------- | --------- |
| "Sign in to sync"     | the outbox waits for a sign-in; the link goes to `/login`  | log in    |
| "N not accepted"      | refused plus stuck entries, N of them                      | alert     |
| "Offline · N waiting" | the device is offline and N entries wait                   | no signal |
| "N waiting"           | N entries wait                                             | clock     |
| "Synced"              | none of the above (offline with nothing waiting is Synced) | check     |

The rows are tried in this order. `deferSignIn` is a sentence: where a sign-in would navigate away from a screen in the
middle of something, the tenant passes it, and the status shows "Sign in to sync" with that sentence under it and no
link.
