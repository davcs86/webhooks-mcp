<!-- tenantkit: generated, do not edit -->
# Design system rules for agents

Binding for every change to a tenant's `ui/` (markup, CSS, components, copy, end-to-end selectors) and to
`@hom3lab/tenant-kit-ui`, for people and agents, together with the repository's own `AGENTS.md`. Where the two meet,
the stricter rule wins. The design system is a contract, not a reference: it is followed, not approximated.

## Sources, in order of authority

1. `DESIGN.md` (rules and **owner decisions**), `COMPONENTS.md` (sizes), `PATTERNS.md` (flows and wording) and
   `PALETTE.md` (the one per-tenant input), in this directory: `.agents/design-system/` in a tenant, `ui/design-system/`
   in the kit.
2. The tenant's own page specification, where it keeps one (a page's states, its wording, its column map), and its
   accepted visual baselines (`ui/e2e/visual/__screenshots__/`).
3. The kit's components as built (`@hom3lab/tenant-kit-ui`) and the `add-screen` skill (how a screen maps onto
   SvelteKit).

A number in a spec beats prose; an accepted baseline beats an older page; an owner decision beats all three. Read the
sources that cover your change **before** you write markup, and compare the result with the baselines.

## Rules

1. **Forms live in sheets.** Every Add or Edit of a record, and every sheet the design names, is a link with a real
   `href` and a `data-drawer` title that opens the same page, in embed mode, in a `FormSheet` (DESIGN 4.1, PATTERNS
   P1). The page is the no-JS and new-tab route. Never add an inline form or a page-only form for such a job. Sheet
   anatomy, failure handling and toasts follow DESIGN 4.2, 4.3 and PATTERNS P1. Pages that are not records (settings,
   Account, sign-in) stay pages. To add one: wrap the page in `FormFrame`, use `FormCancel`, `savedAs('…')` and
   `isEmbed()`; put `data-drawer="<h1 text>"` on every link to it; open it from the list in a `FormSheet` as PATTERNS
   P1 shows. The `add-screen` skill has the whole recipe and the end-to-end test to copy.
2. **One component, one definition.** Use `@hom3lab/tenant-kit-ui`'s components and patterns (`FormSheet`,
   `AppShell`, `navModel`). No second copy of a nav list, a sheet, a chip, a subject line or a field set. Native
   `input/select/textarea` keep the styling layer of DESIGN 4.3. A component the kit lacks is drawn from tokens in the
   tenant, or proposed to the kit; never a restyled copy of a kit component.
3. **Tokens and sizes only.** Colours through tokens, never a raw hex/oklch or a `dark:` utility; a tenant changes
   only the palette (`PALETTE.md`). Sizes, radii and type from DESIGN 5 (targets at least 44 px, text at least 12 px,
   buttons 48, sheet Done 56). No new transition except the sheet and the chevron turn, and none under
   `prefers-reduced-motion`.
4. **Words are part of the design.** Fixed sentences, titles and accessible names are copied from the design and the
   page spec, not reworded. A renamed accessible name updates its end-to-end specs in the same change and is listed
   (DESIGN 10).
5. **No silent deviation.** If the design is silent, contradicts itself or cannot be built as drawn, stop and ask; do
   not pick a look. If an element needs data the app lacks, omit it and list it in the pull request; never fake it.
6. **The design is not edited to fit the code.** These documents change only in the kit, when an owner decides a
   change, and the commit says which decision. A tenant's vendored copy is kit-owned: `tenantkit upgrade` replaces it.

## Done means

A UI change is done only with output from this session of, in `ui/`: `pnpm check` and `pnpm test:e2e` (axe clean in
light and dark at 390, 980 and 1280 px, targets, the palette, the shell and the no-js project). A visible change also
runs `pnpm test:visual`, and rewrites the baselines it changed with `pnpm test:visual:update`, in the same pull
request, after looking at every image.

The pull request description has a **Deviations from the design** section: "none", or each deviation with the owner
decision that allows it.
