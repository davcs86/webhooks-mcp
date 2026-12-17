<!-- tenantkit: generated, do not edit -->
# Design system: core rules + a palette per tenant

The design system every tenant UI of the kit follows, in two layers: the **core**, the same in every tenant (rules,
components, patterns, verification), and the **palette**, the one visual input a tenant sets. It lives in the kit at
`ui/design-system/`; `tenantkit` vendors these documents into every tenant at `.agents/design-system/` as kit-owned
files, which `tenantkit upgrade` replaces with the pinned kit's. `@hom3lab/tenant-kit-ui` implements it.

## Files

| File              | What                                                                                                   |
| ----------------- | ------------------------------------------------------------------------------------------------------ |
| `DESIGN.md`       | CORE rules: layout, navigation, forms, feedback, copy, accessibility, the verification matrix          |
| `COMPONENTS.md`   | CORE contract: every component the package exports, its dimensions, states and accessibility           |
| `PATTERNS.md`     | CORE flows and state catalog (record form, destructive action, filters, authentication, …)             |
| `VERIFICATION.md` | How to prove an implementation matches: tokens and contrast, axe and layout per state, pixel baselines |
| `PALETTE.md`      | The palette: where a tenant writes it, the contrast pairs, the kit's default                           |
| `AGENTS.md`       | The rules a change to a UI follows, and what "done" means                                              |
| `SECTIONS.md`     | Every section of the source design system and the section here that carries it                         |
| `SOURCE`          | The source design system: repository, commit and files (in the kit only)                               |

## Using it in a tenant

1. Keep these documents as they are: they are kit-owned. Improve them in the kit, upstream, not per tenant.
2. Set the palette in `ui/src/routes/layout.css` (`PALETTE.md`); `pnpm test:e2e` re-checks every contrast pair.
3. Build screens from `@hom3lab/tenant-kit-ui` with the `add-screen` skill.
4. The verification matrix runs in the tenant's CI from the first screen: the kit-owned end-to-end tests check the
   kit's pages; each screen the tenant adds brings its own (`VERIFICATION.md`).

## Decisions recorded (the "why" lives next to each rule in DESIGN.md)

- 48 px controls, 44 px floor, 56 px sheet actions: large, forgiving touch targets.
- Sheet first, full page as the no-JS route: the server is the source of truth; JS only enhances.
- ToggleGroup chips (check + fill + border) for every filter/multi-select; RadioGroup rows for single choices; text
  labels for destructive actions.
- One accent, category hues as the only multi-colour; colour never the only signal.
- Light, Dark, Auto with `data-theme` / `data-resolved` set before first paint.
- Neutral, non-judging wording for content about a person's progress or health (a denylist test where a tenant has
  such content).
- Stable accessible names as the end-to-end contract.
- The palette is the only per-tenant input; every other token is the kit's.
- The kit keeps its v1.1 component API (Button `default`, `secondary`, `link`, `sm`) inside the design system's looks
  (`COMPONENTS.md` §1).

## Versioning

Treat `DESIGN.md` changes as semver: a changed number or removed rule is a major; a new component or pattern is a
minor; a clarification is a patch. They ship with the kit's version: a tenant gets them when it upgrades. Record
renames of accessible names in release notes (the kit's README, "Accessible names changed on purpose").
