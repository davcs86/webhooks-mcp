<!-- tenantkit: generated, do not edit -->
# Design system: core rules

Version 1.0 of the kit's design system, adapted from the core layer of the source design system named in `SOURCE`
(its version 1.0, 2026-11-24). This file holds the structure, interaction, accessibility, state and copy rules that
every tenant UI built on `@hom3lab/tenant-kit-ui` follows. The only per-tenant visual input is the palette
(`PALETTE.md`); every other token, size and component look is the kit's.

How to read the rules: **MUST** is checked in review and by the verification matrix (section 12). **SHOULD** is the
default and needs a written reason to depart. **MAY** is optional. A rule marked _(owner decision)_ was an explicit
choice by the owner of the source design system, not an inference; do not reopen it without the owner. Its date and
wording are kept; where the wording named the source product's domain, the word in square brackets replaces it
(section 0.1). A rule marked _(kit owner decision)_ is the kit owner's.

## 0. Layers and files

| Layer              | File                                                  | Changes when                                      |
| ------------------ | ----------------------------------------------------- | ------------------------------------------------- |
| Core rules         | `DESIGN.md` (this file)                               | the interaction model changes                     |
| Core patterns      | `PATTERNS.md`                                         | a new state or flow pattern is added              |
| Component contract | `COMPONENTS.md`                                       | a part is added or its sizes change               |
| Palette            | `PALETTE.md`; the tenant's `ui/src/routes/layout.css` | a tenant restyles; every contrast pair re-checked |
| Verification       | `VERIFICATION.md`                                     | the page or state inventory changes               |
| Agents             | `AGENTS.md`                                           | the way changes are made and proved changes       |
| Source map         | `SECTIONS.md`, `SOURCE`                               | the source design system is read again            |

Target stack: **SvelteKit 3 + Svelte 5 + bits-ui + Tailwind 4 + lucide**, through `@hom3lab/tenant-kit-ui`, whose
tokens use shadcn variable names, so a token change is made once.

### 0.1 Words used here

The source design system was written for one product. Its rules hold for any tenant; where a rule needs an example,
it is written in these placeholder terms:

| Term           | Meaning                                                                                       |
| -------------- | --------------------------------------------------------------------------------------------- |
| item           | a record a person adds, edits or deletes                                                      |
| subject        | what the app's pages are about when the app serves several and a person switches between them |
| member         | a person with access to a subject                                                             |
| manager        | a member who may change the subject and who has access to it                                  |
| contributor    | a member who may add and edit items, and nothing else                                         |
| module         | an optional area of the app that can be switched off for one subject                          |
| category       | a kind of item with its own icon and hue                                                      |
| reference data | a published table the app compares items with, with a source and a retrieval date             |

An app with one subject has no switcher, no module-off state and no per-subject access; those rules then do not
apply.

## 1. Principles

1. **Calm and neutral.** People use the app one-handed, tired, often at night. No celebratory motion, no streaks,
   no scores that grade a person. Copy states facts and the next action. Content about a person's progress or health
   never judges (section 9.5).
2. **Colour is never the only signal.** Every state that colour marks also has a word, a shape or a position (pressed
   chip = fill + border + leading check; error = words + 1.5 px border; reached/not reached = a text line).
3. **Small, stable surface.** One primary action per screen or sheet. One pattern per job: one way to add, one way to
   filter, one way to switch subject, one way to confirm a destructive action.
4. **Server is the source of truth, JavaScript is an enhancement.** Every interaction has a stated no-JS fallback
   that works by navigation or a form POST. The enhanced behaviour (sheet, toast, live theme) must not change what
   the server accepts or refuses. _(owner decision: a screen under the `(offline)` route group is client-rendered and
   needs JavaScript; with JavaScript off it shows one notice, "This screen needs JavaScript", and nothing else. Every
   screen outside the group keeps this rule, and so do the kit's own forms. What the API accepts is unchanged by where
   a command was queued.)_
5. **One definition, many views.** Data, dates, copy, navigation lists and tokens each have one definition that every
   screen reads (one entry list, `navModel`, feeds the phone's tabs, its More sheet and the side nav). Two
   hand-written copies of the same thing are a defect.
6. **Failure is a designed state.** Every write has an offline, server-error and conflict outcome with fixed wording
   (section 8). Every page has an empty state, a not-found state and a "can't reach the server" state.
7. **No hidden truth.** A fact is never available only through colour, hover, long-press or a tooltip.

## 2. Platform and layout

- **Three layouts.** Phone (< 768 px, designed at 390 px), side-nav (768 to 1279 px, designed at 980 px) and wide
  (≥ 1280 px, designed at 1280 px, §2.1). At ≥ 768 the primary navigation moves from a bottom tab bar to a left side
  nav; between 768 and 1279 content is one column, left-aligned in the content area: **720 px at most** for list and
  detail pages, **448 px** for full-page forms (the pages behind sheets, settings pages, the subject chooser). The side
  nav is 225 px wide (200 content + 12 px padding each side + 1 px border); the main area takes the rest. At ≥ 1280
  the content becomes a fixed two-column block (§2.1); there are no fluid multi-column dashboards.
- **Frame.** `main` is the scroll container (`role="main"`); the tab bar or side nav is `role="navigation"` named
  "Primary"; only one of the two is in the accessibility tree at a time. `AppShell` draws both.
- **Safe areas.** The tab bar has 10 px bottom padding plus the platform inset; sheets use `padding: 10px 16px 20px`
  plus the platform inset.
- **Page padding.** `main` has padding `16 16 28` on phone and wide. Vertical rhythm: 18 px between sections on every
  page (the same value on the home page as elsewhere), 12 px between items in a card, 6 px label-to-control. Pages
  outside the shell (sign in, set password, errors) use padding `24 20` and centre their card.
- **Text scales.** The layout MUST survive 200 % text zoom without horizontal scroll: containers are flex/grid with
  `min-width: 0`; names use `overflow-wrap: anywhere`; the only intentionally truncated text is the subject's name in
  the header switcher (ellipsis, full name in the accessible name).

### 2.1 Wide two-column (≥ 1280 px)

_(owner decision, 2026-11-24: "Make 1024px the next breakpoint; anything further than that will have a fixed-width
2-column layout, including lists and forms.". Breakpoint set to **1280** after the owner asked whether it fits better
and confirmed. Meaning of "two columns": a main column plus a context column.)_

- **Three layouts, not two.** Phone (< 768, designed at 390), side-nav (768 to 1279, designed at 980, one column) and
  wide (≥ 1280, designed at 1280). Nothing changes below 1280.
- **Fixed block.** At ≥ 1280 the content block beside the 225 px side nav is **920 px** wide (448 + 24 gap + 448),
  centred in the main area. It does not grow above 1280; extra width is empty margin. Columns are 448 px; row gap 18,
  column gap 24. `main` padding is unchanged.
- **Left = the task, right = context.** The left column holds what the person came to do (the form, the list, the
  current state); the right column holds what supports it (optional fields, history, people, help). **Source order =
  reading order = tab order:** the left column is always earlier in the DOM; the layout never reorders with `order`
  or `grid-area` tricks. The one allowed exception is a page whose DOM already puts its controls first (filters left,
  results right).
- **Full-width blocks.** A block that is not assigned a column spans both (alerts, banners, page-level empty states).
- **Forms.** Every form splits into two field groups: **left = primary fields** (what, when), **right = optional
  fields and notes**, and the Save/Cancel row sits **under the left column**. In the DOM and in tab order Save/Cancel
  comes **last**, after the optional fields (a keyboard user passes every field before Save), although it is drawn
  under the left column. No field is added or removed by the split; below 1280 it is the same single column in the
  same order. The same rule applies to the sheet's page fallback (`FormFrame` is 448 px, and 920 px at ≥ 1280).
- **Sheets** keep their width (480 max); they are not split.
- **Pages outside the shell** (sign in, set password, errors) stay one centred card.
- **Implementation.** `@media (min-width: 1280px)` (Tailwind 4's `xl:`; token `--bp-wide`). Wrap the content in a
  `class="grid xl:grid-cols-[448px_448px] xl:gap-x-6 xl:gap-y-[18px] xl:w-[920px] xl:mx-auto"` container; mark column
  wrappers `display: contents` below 1280 so the DOM is one flat column there. Forms use `xl:grid-rows-[auto_1fr]`
  with the optional group spanning two rows. Never use a container-width media query that depends on the side nav
  being present.

Column map, a worked example (left = main, right = context). A tenant keeps its own map for its pages:

| Page             | Left                                              | Right                            |
| ---------------- | ------------------------------------------------- | -------------------------------- |
| Home             | quick add, latest items                           | what is due, today               |
| Item history     | summary and filters _(exception: controls first)_ | the day-by-day items             |
| Measurements     | the chart, measure tabs                           | the measurements table           |
| A schedule       | status, banner, record one, upcoming              | also available, other            |
| A module page    | the module's list (and its module-off card)       | recent items                     |
| Subject profile  | details, settings                                 | people with access, delete       |
| My profile       | details, password                                 | devices, subjects                |
| Notifications    | push on / off                                     | other channels, no-channel note  |
| Choose a subject | search, list, none                                | add a subject / contributor note |
| Administration   | filter, empty state, rows                         | footnote, sign out               |
| Item form        | the primary fields + Save                         | optional fields, note            |
| Export           | date range + Download                             | modules to include               |
| Add a subject    | name, start date, time zone + Add                 | optional details                 |
| Subject settings | name, start date, time zone + Save                | optional details, thresholds     |
| Access           | people with access                                | add a person                     |

In the kit, the form pages (New token, Add user, Reset password, Change single sign-on) sit in `FormFrame`: 448 px, and the 920 px block at
≥ 1280.

Known imbalances (accepted, not bugs): a page whose right column is much shorter, or empty when an optional section is
hidden. Do not pad them.

## 3. Navigation

### 3.1 Primary

- **Phone:** bottom tab bar: up to three entries marked `primary`, then More. 22 px icons, 12 px labels (floor).
  Current item: `aria-current="page"`, primary colour.
- **Side nav (≥ 768, including wide):** the primary entries, a hairline, then every More entry inline, so each is one
  click. "More" does not exist at ≥ 768. _(owner decision: two fewer clicks.)_
- **One source of both lists.** A single function (`navModel`) returns the tabs, the More list and the side list from
  one entry list (`NavEntry`), so the phone sheet and the side nav cannot drift. In the kit's shell the entries are
  the kit's (Account, Access tokens, and Users and Roles for a person who may read users), then the tenant's own from
  `ui/src/lib/nav.ts`, then Change theme, then **Sign out** (last). An entry only some roles may use is left out for
  the others.
- **Module on/off.** An entry for a module that is switched off for the subject is hidden only where the owner decided
  so. A page reached directly for a switched-off module MUST show its off state (section 8.5), never an empty list.
- **Current page.** Nested routes of a section count as the section (an item form highlights its list's entry; where
  sections nest, the closest one is current).
- **Sign out.** Last entry in More and in the side nav, note "This device". A form POST to the sign-out route that
  clears the local session even if the API cannot be reached.

### 3.2 Header row

One 48 px row built once and shared (`AppShell`'s `header` snippet; the app name by default). In an app with several
subjects, left: the **subject switcher**; right: app-level icon buttons (48 px; a settings link is a link, not an inbox:
no unread dot; `aria-current="page"` on its own page) and a role badge where roles differ per subject.

- Subject switcher: secondary button with the subject's initial, name (one line, ellipsis) and chevron; accessible
  name "[Subject]: {name}. Switch [subject]". _(Owner decision, 2026-12-02: under the name, one 12 px muted line with
  the [subject]'s age and, for a [subject] born early, a second one with the corrected age and the gestation; the row
  then grows past 48 px; the accessible name becomes "[Subject]: {name}, {age}[, {corrected line}]. Switch
  [subject]".)_ The generic rule: one or two 12 px muted lines of the facts a person needs about the subject may sit
  under its name; the row grows and the accessible name carries them. The switcher replaces subject chips and back
  links on module pages. It opens a sheet (section 4.1) with one 64 px row per subject (initial, name wraps, its
  facts, check + `aria-current="true"` on the current one). Above six subjects a "Find a [subject]" field appears
  (with a "No [subject] matches" empty state). Picking saves the choice and returns to the same module for that
  subject; the return target is allow-listed to the subject's pages and defaults to Home. Managers see "Add a
  [subject]"; contributors read that a manager adds one.
- Back links exist only where there is no switcher: the full-page fallback forms ("‹ Users") and account pages
  ("‹ Home", "‹ Account"). The "‹" is decorative (`aria-hidden`); the accessible name is the label alone
  (`PageHeader`'s `back`).
- The sheet-hosted copy of a page hides the header, tabs, back link, title and any subject line (section 4.1;
  `FormFrame`).

The kit's shell draws the row with the app name and leaves a switcher to the tenant (`header` snippet).

### 3.3 Title line

A page's title is an `h1` (30 px, `PageHeader`). _(Owner decision, 2026-12-02: no page about a [subject] has an age
line any more; the header's [subject] switcher shows the age, and the corrected age for a [subject] born early. On
Home the `h1` with the [subject]'s name is visually hidden. [One module's page] keeps the sentence "[how its ages are
counted]".)_ The generic rule: facts about the subject live in the switcher, not under each title; a page that needs a
standing note about how it counts keeps one sentence. Account pages (a person's own profile and settings, an
administration list): `h1` then a 1 px hairline instead of a subject line (`PageHeader`'s `rule`). Module titles are the module name only (a module's name, not "{module} for
{subject}"): the subject is in the header. _(owner decision.)_

### 3.4 Pages outside the shell

Sign in, set password (invite and reset), 404 and 503 render with no tabs, header or switcher, so a failing API cannot
break them. An administration surface separate from the app has its own sign-in and no app navigation. The kit renders
sign in (`LoginScreen`) outside the shell; it renders no 404 or 503 page of its own yet (they arrive with the tenant
slots of a later kit version).

## 4. Forms and sheets

### 4.1 Sheet first, page as the no-JS route _(owner decision)_

Every "Add" or "Edit" of a record is a link with a real `href` to a form page and a `data-drawer="Title"` attribute.

- **With JS:** a click opens a bottom sheet (92 % max height, handle, close button, Escape, overlay tap, focus returns
  to the trigger) and renders the same page inside it in embed mode (`FormSheet`). Saving closes the sheet, refreshes
  the list and shows the result as a toast; Cancel closes without a toast.
- **Without JS, or a modified click (new tab):** the link navigates to the full page. The form posts, and the response
  is a redirect with the message, or the page with the action's answer.
- Settings screens (subject profile, notifications, Account) are pages, not sheets: they are not add/edit of a
  record.
- Mapping: SvelteKit shallow routing (`preloadData`, then `pushState` with the page's data in `page.state`), with the
  plain route serving direct visits and no-JS. The kit's shell does this for the pages its layout lists
  (`DrawerHost`, `drawerRoutes`); a tenant's list page opens its own forms in its own `FormSheet` (`PATTERNS.md` P1).
- **Standalone pages (owner decision, 2026-11-24).** Add a [subject] (`/[subjects]/new`), [Subject] settings
  (`/[subjects]/[id]/settings`) and Access (`/[subjects]/[id]/access`) have their own pages, the no-JS routes of the
  sheets of the same name. Add a [subject] and [Subject] settings share one field set and one validation function with
  the sheet ([the subject's fields], time zone defaulting to the device's; [Subject] settings adds [its thresholds]).
  Choose a [subject] (`/[subjects]`) is the no-JS page of the header's switcher. The Modules sheet has **no designed
  page**; its no-JS route is not specified (flag it before building). The generic rule: a sheet that creates or edits
  the subject itself, or its access, has its own page; the switcher has one; a sheet without a designed page is
  flagged before it is built.

### 4.2 Sheet anatomy

Bottom sheet, max width 480 px, radius `20 20 0 0`, handle 36 × 4 px (radius 2), title 18/600, close button 44+ px
with name "Close", content gap 14 px, **Done/Save 56 px** (large button), Cancel beside it. Overlay `--overlay` (a
palette token). Opening a sheet moves focus into it; the trigger's name is stable.

### 4.3 Validation and failure

- Field-level messages sit under the field, `role="alert"` is not used per field; the field gets `aria-invalid="true"`
  and `aria-describedby` to its message; the message uses words (never colour alone), 12.5 px/600 (`Field`'s
  `error`).
- A form-level summary alert ("Check the fields with a message.") appears above the fields when any field is refused
  (`FormErrorSummary`).
- A **failed save** (offline/server) keeps the sheet open, keeps every value, and shows an alert "Couldn't save.
  {reason}" inside the sheet (`failedSave`). A toast is used only when no sheet is open. Retry is the same button.
- **Conflicts** (another device changed the thing) show the fixed sentences in 8.2 and refresh the list in place.
- Dates: never in the future beyond a 5-minute tolerance; never before the subject's start date; error words state the
  rule ("The date can't be in the future.").
- Passwords: at least `MIN_PASSWORD_LENGTH` characters (16, the kit's identity floor; the source product's 12 is below
  it); mismatch is refused on the confirm field (`passwordProblem`).
- `novalidate` on forms so only the app's messages show, never the browser's bubbles.
- Inputs, selects and textareas: 16 px text (prevents iOS focus zoom), 48 px high (44 px for narrow inline fields),
  radius 8, `0 12px` padding, 1 px `--input` border, `--background` fill, shadow `0 1px 2px rgb(0 0 0 / .05)`. Focus:
  border becomes `--primary` and a 3 px ring (`--primary` at 32 %) is added. `aria-invalid="true"` switches the border
  colour to `--destructive`; the message beside it carries the meaning.

### 4.4 Choices

- **Filters and multi-select = ToggleGroup chip** (44 px, radius 8, pressed = soft fill + primary border + leading
  check, `aria-pressed`). Used by every list filter, an export's module choice, an administration status filter and
  every option group. The old pill is retired. _(owner decision.)_
- **Single choice in a sheet** (theme, role, units) = RadioGroup rows (20 px radio, label + one-line description).
  **Booleans** = Checkbox (20 px, accent = primary).
- **Native elements under the styling layer.** The control layer styles native `input/select/textarea`, so the no-JS
  pages look identical and no markup depends on JS.

### 4.5 Destructive actions

Destructive and irreversible actions keep a **text label** ("Remove", "Remove access", "Delete this item") and reveal
a confirm: card fill, 1.5 px destructive border and text, consequence sentence first ("Items stay and keep their
name."). Deleting a subject is two steps (consequence list, then type the name + tick). Undo (toast action) is offered
for reversible edits (role change, remove, add, mark/unmark, disable/enable) and, by owner decision of 2026-11-26, for
deleting an entry of the seven daily [categories] (a client-held re-POST); not for any other permanent deletion. The
generic rule: Undo for a permanent deletion only where an owner decided it, and then by re-posting what the client
still holds. In the kit: Disable and Enable are direct with Undo; revoking an access token and unlinking a user's
single sign-on ask first (`AlertDialog`).

## 5. Components and sizes (summary; the contract is `COMPONENTS.md`)

| Thing                                | Size                                                                                                                                                                             | Notes                                                                                                                                                   |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Minimum target                       | 44 px (`--target-min`)                                                                                                                                                           | every tappable thing, rows, links, summaries, chips                                                                                                     |
| Button default                       | 48 px (`--control-height`), radius 12, 15/600                                                                                                                                    | `box-sizing: border-box`, border included in the 48                                                                                                     |
| Primary action                       | 52 px on standalone pages (auth, `xl`), 48 elsewhere                                                                                                                             | one per screen/sheet                                                                                                                                    |
| Large (sheet submit + Cancel)        | 56 px (`lg`), radius 14, 16/600                                                                                                                                                  |                                                                                                                                                         |
| Icon button                          | 48 × 48, stable accessible name + `title`                                                                                                                                        | repeated non-destructive row actions: Edit (pencil), Choose a date (calendar); a chart's zoom controls ([measurement] chart, owner decision 2026-12-02) |
| Chip (ToggleGroup)                   | 44 px, radius 8                                                                                                                                                                  |                                                                                                                                                         |
| Card                                 | 1 px border, `--card`; radius is **tiered by role**: 12 for item cards in dense lists, 14 for summary and row cards, 16 for form, settings and section cards and for disclosures | content gap 10-12                                                                                                                                       |
| Badge                                | 12/600, radius 99, `3px 8px`, 1 px border                                                                                                                                        |                                                                                                                                                         |
| Category chip                        | 38 px by default (history rows, home tiles); 36 in dense home lists, 40 on running cards in history, 44 on running cards on home; radius 12 always                               | category hue (a tenant's own token); not a kit component                                                                                                |
| Progress (owner decision 2026-12-02) | 8 px track, radius full, `--muted` track, [category]-hue bar, no transition                                                                                                      | label and value in the row above (`Progress`; the kit's bar is `--primary`)                                                                             |
| Text floor                           | 12 px                                                                                                                                                                            | only chart tick labels are 11 px                                                                                                                        |

**Button roles.** Primary: filled, one per screen. Secondary: card fill + 1 px border. Destructive confirm: card fill
\+ 1.5 px destructive border and text. Page-level actions are text buttons; repeated row actions are icon buttons (the
one exception to "text label").

## 6. Lists, cards and disclosure

- **Grouped cards.** A list of grouped records (items by a shared date or stage) is one card per group with a chevron
  header; the current group opens by default; each item is an inner row/card. The chevron is the same everywhere and
  rotates when open (motion only if the user allows it). Disclosure summaries are ≥ 44 px (`Collapsible`).
- **Rows** (history, a module's items): tile + title and detail on the left, time on the right; a flat hairline between
  rows. A row opens an Edit sheet.
- **Empty state = an invitation.** One sentence of what is empty and the action that fills it ("Nothing added yet" +
  the add control). Never a blank panel.
- **Pagination.** "Older" link/button at the end of a time list; the first page is always the newest.

## 7. Theming

- One preference, `light | dark | auto`, default Auto. Auto follows `prefers-color-scheme` live (no reload) and
  across open tabs (`storage` event).
- Theme sheet (`ThemeSheet`): a RadioGroup (Light, Dark, Auto) with one-line descriptions; a choice applies at once
  (live preview); Done is 56 px.
- Mechanism: the `<html>` element carries `data-theme="light|dark|auto"` (server-rendered from the `tenantkit_theme`
  cookie, `THEME_COOKIE`, so it works with no JS) and `data-resolved="light|dark"` (set by an inline head script,
  `THEME_RESOLVE_SCRIPT`, **before first paint**; for `auto` it reads `prefers-color-scheme`). Dark values apply for
  `[data-theme=dark]` or `[data-resolved=dark]`; a `prefers-color-scheme: dark` media block is the fallback when
  neither attribute is set or JS is off. There is no `.dark` class: the Tailwind `dark:` variant is remapped to these
  attributes with `@custom-variant dark`. In a tenant the kit-owned `ui/src/hooks.server.ts` renders both into the
  tenant's `app.html` (which keeps `data-theme="%theme%"`).
- Both themes MUST pass the same contrast bar (text ≥ 4.5:1, large text and UI boundaries ≥ 3:1): `CONTRAST_PAIRS`,
  listed in `PALETTE.md`. A colour that is used on an inverted surface (toast) is checked on that surface.
- Print layouts are fixed light, greyscale, A4: they are print artefacts, not themes (`COMPONENTS.md` §13).

## 8. Feedback and states

### 8.1 Feedback components

| Kind              | Anatomy                                                                                                                                                                                                                                                                                                      | Use                                                                      |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------ |
| **Toast**         | inverse surface (`--foreground` background, `--background` text), radius 12, 14 px, shadow menu, `z` above sheets, auto-dismiss 6 s (9 s for a failure that offers Try again, announced as `role="alert"`; others `role="status"`); actions are 44 px: Undo, Try again, View, or the next step a flow offers | result of a write when no sheet is open (`Toaster`, `toast`)             |
| **Alert** (error) | `role="alert"`, 1.5 px solid `--foreground` border, `--background` fill, radius 12, 13.5 px, bold lead ("Couldn't save.")                                                                                                                                                                                    | a failure the user must read; inside the sheet or page where it happened |
| **Status**        | `role="status"`, same box, muted                                                                                                                                                                                                                                                                             | a neutral outcome ("Marked as done: ...")                                |
| **Field message** | under the field, 12.5/600, words                                                                                                                                                                                                                                                                             | a refused field                                                          |

Toast action colour is its own token (`--toast-link`) because the toast surface is inverted: on a light-theme toast
(dark surface) it is light; on a dark-theme toast (light surface) it is dark. Never reuse `--primary` there.

### 8.2 Write outcomes (fixed wording)

| Outcome                                     | Sentence                                                                              |
| ------------------------------------------- | ------------------------------------------------------------------------------------- |
| Offline                                     | "No connection, so this wasn't saved. Try again when you're back online."             |
| Server error                                | "Something went wrong on our side and this wasn't saved. Try again in a moment."      |
| Already running (another device started it) | "Someone else already started this on another phone. It's shown now."                 |
| Already ended                               | "Someone else already ended this on another phone. It's updated now."                 |
| Deleted by someone else                     | "Someone deleted this entry, so it can't be saved. It's been removed from your list." |
| Rate limited                                | "Too many attempts, try again in a minute"                                            |

Offline and server error MUST be distinguishable only by cause and keep the typed values (`savedAs` words both).
Optimistic UI is not used for writes whose refusal is possible; the control shows its busy state until the server
answers. The one exception is a screen under the `(offline)` route group, below.

**Write outcomes under `(offline)`** _(owner decision)_. A write there is the opposite: saved on the device at once,
sent later, possibly refused later. These sentences are used only under the group; every other screen keeps the table
above.

| Outcome                          | Sentence                                                                                  |
| -------------------------------- | ----------------------------------------------------------------------------------------- |
| Saved on the device              | "Saved on this phone. It will be sent when you're back online."                           |
| Sent                             | no message: the sync status changes (section 8.7)                                         |
| Refused later                    | "This couldn't be saved to your account: <refusal>. It's kept here until you discard it." |
| Stuck (the server keeps failing) | "Something went wrong on our side and this hasn't been sent. Try again, or discard it."   |

`<refusal>` is the name the API gave, and the field when it named one. A refused or stuck change is kept until the
person discards it: nothing is dropped without them (`PATTERNS.md` P15).

### 8.3 Page states

Every page defines: **normal**, **empty**, **module off**, **not found** (one page for unknown, no grant and wrong
role, never revealing existence), **can't reach the server** (503: session kept, "Try again"). Pages outside the shell
have their own copies.

### 8.4 Authentication outcomes

Wrong username or password is **one** message ("Incorrect username or password"), username kept, password cleared.
Blank fields are refused on the field. Used, expired and unknown links are one message ("This link is no longer
valid. Ask the person who sent it for a new one.") with how long that kind of link lasts. No "show password" toggle,
no "forgot password" link (a manager or an administrator issues reset links). The kit's `LoginScreen` follows the
sign-in rule; the kit sends no links: an administrator sets a new password on the Reset password page.

### 8.5 Module off

The page shows "{Module} is switched off for {subject}", states that data is kept, hides add controls and lists, and
offers "Open modules" to a manager only (a contributor reads that a manager can switch it on).

### 8.6 Last-manager and access rules

A subject always has at least one active manager. The check is made on the server inside the change; the UI states
the rule where it would apply ("A [subject] needs at least one manager.") and does not offer the action to a
contributor. Leaving is for contributors only. The kit applies the same rule to user administration: a disable or a
role revocation that would leave no enabled user holding `tenantkit_users:manage` is refused, and `UsersScreen` shows
why (`lockedOut`).

### 8.7 Sync status

In a tenant with offline screens a status in the shell header says where the person's changes are, in one word and a
count, with an icon, never colour alone (principle 2): "Synced", "N waiting", "Offline · N waiting", "Sign in to sync"
or "N not accepted" (`SyncStatus`, `COMPONENTS.md` §19). It opens the sync sheet (`SyncSheet`, `PATTERNS.md` P15).
Offline with nothing waiting reads "Synced": there is nothing to say. The offline shell's own notices are "You are
offline" and "Sign in needs a connection".

## 9. Copy and voice

1. Sentence case everywhere, plain verbs, no filler, no exclamation marks, no apologising ("Couldn't save." not
   "Sorry!").
2. Actions say what happens ("Save changes", "Add item now"). **An action keeps one name through the whole flow** (a
   button "Publish" produces a toast "Published").
3. Name things by what the user knows, not how the system is built ("Notification settings", not the transport's own
   term, except where the user must type it).
4. Errors say what happened and what to do, in the interface's voice.
5. **Content about a person's progress or health never judges.** Banned in such wording: late, behind, delayed,
   delay, normal, abnormal, typical, atypical, on track, ahead, missed, missing, concern, worry, should, red flag,
   warning. No colour, status icon, check, count or progress on such an item. Reached and not reached differ only by
   the "Reached on {d Month yyyy}" line. Required reference sentences and attributions stay visible. A test asserts
   the denylist. A tenant with such content keeps its own list and test.
6. Typographic apostrophes (’) in prose; straight only in code.
7. Numbers: durations as "4 months 13 days", any corrected figure on the next line, stated with its basis; times in
   the subject's time zone, stated once on the page ("Times are in America/Los_Angeles").
8. Names of people and subjects are user data: they wrap anywhere, never truncate except the switcher button.

## 10. Accessibility contract

- **Targets** ≥ 44 px; buttons 48; sheet Done 56. Rows and summaries included.
- **Names are stable.** Accessible names are part of the test surface (e2e uses them). Rename only on purpose and
  list every rename in the release notes; the kit's are in its README's "Accessible names changed on purpose".
- **Focus** is one rule: `:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px }` (the source names
  `--primary`; the kit's `--ring` is the palette token for it, 3:1 against every surface); form controls instead
  turn the border `--primary` and add a 3 px ring (section 4.3). Focus moves into a sheet on open and returns to the
  trigger on close.
- **Landmarks** `main`, `role="navigation"` named "Primary", one `h1` per page, headings in order, no duplicate ids.
- **Colour** is never the only signal; contrast per section 7.
- **State exposure:** toggles use `aria-pressed`; the current item `aria-current`; disclosures use native
  `details/summary`; errors `aria-invalid` + `aria-describedby`; alerts `role="alert"`, status `role="status"`.
- **Motion:** nothing moves on its own. User-triggered motion (chevron turn, sheet open) is allowed and MUST respect
  `prefers-reduced-motion`.
- **Zoom/reflow:** 200 % zoom, no horizontal scroll; 390, 980 and 1280 px all axe-clean.

## 11. Data, units and time

- One store defines items, dates, units and wording; screens never recompute a derived figure (an age, a total) by
  themselves.
- Durations count from the subject's start date. Where a corrected figure applies, it is shown on the next line and
  used for comparisons with reference data, with the source stated (in the source product: an age corrected for an
  early start).
- Units are a per-account preference (for example kg·cm / lb·in; ml / oz) and the same value is shown in every place;
  items store canonical units.
- Reference data is labelled with its source and retrieval date and never claims to be a diagnosis. Values outside a
  reference's range are listed and not scored, with the neutral reason "this source has no table for this age".

## 12. Verification matrix (the definition of done)

Every page, in every documented state, in **six variants**: phone-light, phone-dark (390 px), desktop-light,
desktop-dark (980 px, side nav), wide-light, wide-dark (1280 px, two-column). How the kit and a tenant run them:
`VERIFICATION.md`.

1. **axe** (wcag2a, wcag2aa, wcag21aa, best-practice): zero violations, on every state that has a screenshot, not just
   the default.
2. **Targets** ≥ 44 px (audit script), text floor 12 px.
3. **Names**: the accessible-name list is diffed against the previous release; each difference is intentional and
   recorded.
4. **No-JS**: every interaction has its navigation/POST route and the same refusals.
5. **Fonts**: verification runs with the product font loaded (a fallback font changes wrapping and masks overflow).
   The kit's `tailwind.css` loads Geist and Geist Mono from the package's own dependencies.
6. **Copy**: the denylist test, the fixed failure sentences, the neutral-wording test.
7. Not covered by automation (state it in the release notes): screen readers, real devices, Safari/Firefox, the no-JS
   render beyond the kit's no-js project.

## 13. Demonstration-only things that MUST NOT ship

The source's prototype simulation panel (next save, theme, layout, role and scenario switchers), its "Prototype only"
boxes, sample data, its iframe sheet host and its 34 px segment controls existed to demonstrate states and never ship.
In the kit the same holds for the reference tenant's demonstration pages, its `control` endpoint and its seeded
records: they live in the kit's test data, laid over a throwaway copy, and never reach a tenant.
