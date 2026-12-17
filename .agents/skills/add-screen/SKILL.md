---
# tenantkit: generated, do not edit
name: add-screen
description: Add a page to a tenant-kit tenant's generated UI (ui/), from route and load function to the generated client call, design-system components and its end-to-end test. Use when a tenant needs a new screen, list, form or detail page, or its own app shell, account page sections, server hook or pages reachable without signing in.
---

# Add a screen to the UI

The UI in `ui/` is a SvelteKit app. Everything server-side comes from `@hom3lab/tenant-kit-server`, everything visual
from `@hom3lab/tenant-kit-ui`. A screen is a route that loads data on the server through the generated client and
renders it with the design system. Files whose first line says `tenantkit: generated, do not edit` belong to the kit;
change only the files this skill names.

The design system is a contract: `.agents/design-system/` holds its rules (`DESIGN.md`), the components and their sizes
(`COMPONENTS.md`), the flows (`PATTERNS.md`, P1 to P8 in every tenant), the palette (`PALETTE.md`), the checks
(`VERIFICATION.md`) and the rules a UI change follows (`AGENTS.md`). Read the parts your screen touches before writing
markup; where they are silent, ask rather than pick a look.

## Where things go

| What | Where | Owner |
|---|---|---|
| Pages for signed-in people, inside the app shell | `ui/src/routes/(app)/<screen>/` | you |
| A record's add and edit pages, which open in a sheet | `ui/src/routes/(app)/<screen>/new/`, `<screen>/[id]/edit/` | you |
| Main navigation entries | `ui/src/lib/nav.ts` | you |
| The shell around every page in `(app)` (the layout slot) | `ui/src/lib/slots/Layout.svelte` | you |
| Your sections of the account page | `ui/src/lib/slots/account.ts` | you |
| Your own server hook | `ui/src/lib/slots/handle.ts` | you |
| The palette | `ui/src/routes/layout.css` | you |
| The API client and environment | `ui/src/lib/server/api.ts` (`server()`) | kit |
| TypeScript for your contracts | `ui/src/lib/gen/<pkg>/v1/<pkg>_pb.ts`, from `go tool tenantkit gen` | generated |
| End-to-end tests | `ui/e2e/<screen>.spec.ts`; `ui/e2e/env.ts` has the run's accounts and `signIn` | you (env.ts: kit) |
| Visual tests | `ui/e2e/visual/<screen>.visual.spec.ts`; baselines in `ui/e2e/visual/__screenshots__/<project>/` | you |
| The kit's own checks: axe, targets, palette, shell, no-JS | `ui/e2e/*.spec.ts` with the header; `ui/e2e/views.ts` has `WIDTHS` and `viewport` | kit |

Every path except `/login`, `/logout`, the health routes and your `ui.public_paths` (below) already redirects an
anonymous visitor to `/login` (a GET with the page as `next`: signing in, with a password or single sign-on, returns
there when it is a path of this app; v1.4.2), and the `(app)` layout gives each page `data.user` (`username`, `roles`) and `data.canReadUsers`. The kit owns
`(app)/account/` (with `account/tokens/`) and `(app)/admin/` (users, roles): put your screens elsewhere.

## Slots

Three files under `ui/src/lib/slots/` are yours, written once with a default that changes nothing (by
`tenantkit upgrade` too, when absent); the kit's own files call them:

- `Layout.svelte` draws the shell around every page in `(app)`. The kit's layout hands it `appName`, `entries` (the
  kit's, then `lib/nav.ts`), `drawer` (the kit's pages a drawer link opens in a sheet), the signed-in `user` and
  `children`. The default draws the kit's `AppShell`; draw your own there, following the design system.
- `account.ts` exports `sections`, drawn in order after the kit's own on the account page, each in a card titled
  `title`: `{id, title, component, load?}`. `load(event, api)` runs on the server with the API's clients for the
  signed-in person, and `component` gets what it returns as `data`. The module also reaches the browser, so it never
  imports `$lib/server`: call the API through `api` (`api.session.listSessions({})` lists the person's own sessions;
  `api.service(...)` reaches your own). From v1.4.2 a section may also have `actions` and `visible` (the type is
  `AccountSection` in the kit's `lib/account-sections.ts`): `actions: { save: async (event, api) => ... }` is posted as
  `?/<id>.save` (`<form method="POST" action="?/nickname.save">`, letters, digits, `_` and `-` in both names), and what
  it returns, or its `fail()`'s data, comes back to that section only, as its `form`, with `section: <id>` added; the
  kit's password card never sees it. `visible: (user) => user.roles.includes('parent')` hides the section from anyone
  else: its `load` does not run for them and its actions answer 404. Once a section has actions, the password card posts
  `?/password` instead of the default action (SvelteKit allows no default beside named actions); nothing else changes.
- `handle.ts` exports `handle`, which the kit runs on every request after it has read the session
  (`event.locals.user`) and before it sends an anonymous visitor to `/login`.

`ui: {public_paths: [...]}` in `tenantkit.yaml` adds your paths an anonymous visitor reaches: an exact path such as
`/theme`, or a pattern such as `/invite/*` for every path below `/invite/` (not `/invite` itself). `/`, `/*`, a `.` or
`..` segment and a repeat are refused. Put a public page outside `(app)/`, whose layout still sends a visitor without
a session to `/login`, and never assume a signed-in person there. Unset, the kit's set is unchanged.

A public page calls the API through `server().api.anonymous()` and nothing else: its clients send no credential, so
the API sees an anonymous caller and only methods whose access is `public` answer. `forRequest` and `forService` send
the UI server's internal token, which would give a page open to the internet the UI server's privilege. The API cannot
see the visitor's address on an anonymous call; throttle such a page with the manifest's `rate_limits`.

With `ui: {offline: true}` a fourth slot, `worker.ts`, holds worker code of your own, and the layout slot is also
handed `sync`: the outbox's status for `SyncStatus`, the sync page's link and the sign-out that keeps unsent changes. A screen that must work with no connection goes under
`ui/src/routes/(offline)/`: the `add-offline-screen` skill.

## Steps

1. **Contract first.** If the screen needs a method the API lacks, add it to `proto/<pkg>/v1/` with its access
   rule, implement it in `api/internal/service/`, then run `go tool tenantkit gen`; it regenerates Go and
   `ui/src/lib/gen/`.

2. **Load on the server.** `ui/src/routes/(app)/items/+page.server.ts`:

   ```ts
   import { toHttpError } from '@hom3lab/tenant-kit-server';
   import { ReportsService } from '../../../lib/gen/reports/v1/reports_pb.js';
   import { server } from '../../../lib/server/api.js';
   import type { PageServerLoad } from './$types';

   export const load: PageServerLoad = async (event) => {
   	try {
   		const res = await server().api.forRequest(event).service(ReportsService).listItems({});
   		return { items: res.items.map(({ id, title }) => ({ id, title })) };
   	} catch (err) {
   		throw toHttpError(err);
   	}
   };
   ```

   `forRequest(event)` sends the signed-in person's session, so the API checks their permission. Return plain
   objects with only the fields the page shows. `toHttpError` turns a failed call into 401, 403, 429, 503 or 500
   with a fixed message; the API's own text never reaches the browser. Never call the API from the browser and
   never read `process.env`: `server()` holds the environment.

3. **Render with the design system.** `ui/src/routes/(app)/items/+page.svelte`:

   ```svelte
   <script lang="ts">
   	import { PageHeader, Table } from '@hom3lab/tenant-kit-ui';

   	let { data } = $props();
   </script>

   <svelte:head><title>Items</title></svelte:head>

   <PageHeader title="Items" />
   <Table.Root label="Items">
   	<Table.Header>
   		<Table.Row><Table.Head>Title</Table.Head></Table.Row>
   	</Table.Header>
   	<Table.Body>
   		{#each data.items as item (item.id)}
   			<Table.Row><Table.Cell>{item.title}</Table.Cell></Table.Row>
   		{/each}
   	</Table.Body>
   </Table.Root>
   ```

   Use the package's components (`COMPONENTS.md` lists every one with its sizes: `PageHeader`, `Card.*`, `Table.*`,
   `Field`, `Input`, `Textarea`, `Checkbox`, `RadioGroup.*`, `ToggleGroup.*`, `Collapsible.*`, `Button`, `Alert.*`,
   `AlertDialog.*`, `Sheet.*`, `Badge`, `Progress`, `FormErrorSummary`) and Tailwind classes that read its tokens
   (`bg-card`, `text-muted-foreground`). Never a raw colour, a `dark:` utility or an arbitrary size; restyle only by
   the palette in `ui/src/routes/layout.css` (`PALETTE.md`). Exactly one `h1` per page: `PageHeader` renders it. A
   list or detail page is at most 720 px wide (`max-w-180`); from 1280 px, content is the fixed two-column block,
   the task left and its context right, in DOM order (`DESIGN.md` §2.1). An empty list is an invitation: one sentence
   and the action that fills it (P4, P6).

4. **Forms are sheets over their own pages** (`DESIGN.md` §4.1, `PATTERNS.md` P1). Each Add or Edit of a record is a
   page with a form action; with JavaScript the list opens that page in a `FormSheet` over itself, and without it
   the link goes to the page. Settings that are not a record stay pages. The form page,
   `ui/src/routes/(app)/items/new/+page.server.ts`:

   ```ts
   import { toHttpError } from '@hom3lab/tenant-kit-server';
   import { fail, redirect } from '@sveltejs/kit';
   import { ReportsService } from '../../../../lib/gen/reports/v1/reports_pb.js';
   import { server } from '../../../../lib/server/api.js';
   import type { Actions } from './$types';

   export const actions: Actions = {
   	default: async (event) => {
   		const title = String((await event.request.formData()).get('title') ?? '').trim();
   		if (title === '') return fail(400, { title, errors: { title: 'Enter a title' } });
   		try {
   			await server().api.forRequest(event).service(ReportsService).createItem({ title });
   		} catch (err) {
   			throw toHttpError(err);
   		}
   		redirect(303, '/items');
   	}
   };
   ```

   A refusal returns `fail(400, …)` with every value and a message per field, in words that state the rule; a
   failure of the API becomes an error, which keeps the sheet open with "Couldn't save." and every value. Its page,
   `items/new/+page.svelte`, renders the same form as a page and, inside a sheet, without its header (`FormFrame`):

   ```svelte
   <script lang="ts">
   	import { enhance } from '$app/forms';
   	import { Button, Field, FormCancel, FormFrame, Input, PageHeader } from '@hom3lab/tenant-kit-ui';
   	import { savedInSheet } from '../sheet.js';

   	let { form } = $props();
   </script>

   <FormFrame documentTitle="Add item">
   	{#snippet chrome()}
   		<PageHeader title="Add item" back={{ href: '/items', label: 'Items' }} />
   	{/snippet}
   	<form
   		method="POST"
   		action="/items/new"
   		class="flex flex-col gap-3.5"
   		novalidate
   		use:enhance={savedInSheet('Item added')}
   	>
   		<Field label="Title" error={form?.errors?.title}>
   			{#snippet children(control)}
   				<Input {...control} name="title" autocomplete="off" value={form?.title ?? ''} />
   			{/snippet}
   		</Field>
   		<div class="grid grid-cols-[repeat(auto-fit,minmax(9.375rem,1fr))] gap-2">
   			<Button type="submit" size="lg">Add item</Button>
   			<FormCancel href="/items" />
   		</div>
   	</form>
   </FormFrame>
   ```

   The shell's own sheet opens the kit's form pages only, so the list opens yours in its own `FormSheet`, with the
   page's data kept in `page.state` under a key of its own (never `drawer`, the shell's). `items/sheet.ts`:

   ```ts
   import type { SubmitFunction } from '$app/forms';
   import { invalidateAll } from '$app/navigation';
   import { page } from '$app/state';
   import { failedSave, toast } from '@hom3lab/tenant-kit-ui';

   /** The list's open sheet: the form page's href, the sheet's title and the page's loaded data. */
   export type OpenSheet = { href: string; title: string; data: Record<string, unknown> };

   export const openSheet = (): OpenSheet | undefined =>
   	(page.state as { items?: OpenSheet } | undefined)?.items;

   const SERVER_ERROR =
   	"Something went wrong on our side and this wasn't saved. Try again in a moment.";

   /** In the sheet, a save closes it, refreshes the list and toasts message; a refusal stays in the sheet; a
    * failure keeps the sheet and every value. As a page, SvelteKit applies the answer. */
   export function savedInSheet(message: string): SubmitFunction {
   	return () =>
   		async ({ result, update }) => {
   			if (result.type === 'error') {
   				failedSave(SERVER_ERROR);
   				return;
   			}
   			if (!openSheet() || result.type === 'failure') {
   				await update({ reset: false });
   				return;
   			}
   			history.back();
   			for (let i = 0; i < 100 && openSheet(); i++) await new Promise((r) => setTimeout(r, 20));
   			await invalidateAll();
   			toast.dismiss();
   			toast(message);
   		};
   }
   ```

   The list page links to the form page, marked `data-drawer` with the sheet's title, and opens it in the sheet on a
   plain click (any other click, and every click without JavaScript, follows the link):

   ```svelte
   <script lang="ts">
   	import { goto, preloadData } from '$app/navigation';
   	import { page } from '$app/state';
   	import { Button, FormSheet, PageHeader } from '@hom3lab/tenant-kit-ui';
   	import NewItem from './new/+page.svelte';
   	import { openSheet, type OpenSheet } from './sheet.js';

   	let { data } = $props();
   	const open = $derived(openSheet());

   	async function inSheet(e: MouseEvent, title: string) {
   		if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey)
   			return;
   		const a = e.currentTarget as HTMLAnchorElement;
   		e.preventDefault();
   		const result = await preloadData(a.href);
   		if (result.type !== 'loaded' || result.status !== 200) return goto(a.href);
   		const items: OpenSheet = { href: a.pathname, title, data: result.data };
   		await goto(a.href, { state: { items } as App.PageState, shallow: true });
   	}
   </script>

   <PageHeader title="Items">
   	{#snippet actions()}
   		<Button href="/items/new" data-drawer="Add item" onclick={(e: MouseEvent) => inSheet(e, 'Add item')}>
   			Add item
   		</Button>
   	{/snippet}
   </PageHeader>
   <!-- the list, as in step 3 -->

   {#if open}
   	<FormSheet title={open.title} open onClose={() => history.back()}>
   		<NewItem data={open.data as never} form={page.form as never} />
   	</FormSheet>
   {/if}
   ```

   An Edit page (`items/[id]/edit/`) is the same with a load function; the list opens whichever page the link names.
   The sheet's Escape, Close and overlay return to the list and focus the link. A destructive action keeps its word
   and asks in an `AlertDialog` or an inline confirm, or offers Undo in a toast when it can be undone (P2); a toast
   names the result in the action's own words (P3). Filters are `ToggleGroup` chips, or checkboxes in a GET form
   without JavaScript (P4).

5. **Navigation.** Add `{ href: '/items', label: 'Items' }` to `ui/src/lib/nav.ts`. The shell shows the kit's
   entries, then yours, then Change theme and Sign out: as tabs and a More sheet on a phone, a side navigation from
   768 px (`DESIGN.md` §3.1). To make an entry one of the phone's tabs (up to three), type the list as the
   package's `NavEntry[]` and give it `primary: true`; `note` is its line in More.

6. **Test it** against the verification matrix (`VERIFICATION.md`): axe in light and dark at 390, 980 and 1280 px,
   the sheet with JavaScript and the page without. `ui/e2e/items.spec.ts`:

   ```ts
   import AxeBuilder from '@axe-core/playwright';
   import { expect, test } from '@playwright/test';
   import { person, signIn } from './env';
   import { viewport, WIDTHS } from './views';

   for (const theme of ['light', 'dark'] as const) {
   	test.describe(`${theme} theme`, () => {
   		test.use({ colorScheme: theme });
   		test('items passes axe at every width', async ({ page }) => {
   			await signIn(page, person);
   			for (const width of WIDTHS) {
   				await page.setViewportSize(viewport(width));
   				await page.goto('/items');
   				await expect(page.getByRole('heading', { level: 1, name: 'Items' })).toBeVisible();
   				expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
   			}
   		});
   	});
   }

   test('Add item opens a sheet and adds the item', async ({ page }) => {
   	await signIn(page, person);
   	await page.goto('/items');
   	await page.waitForLoadState('networkidle');
   	await page.getByRole('link', { name: 'Add item' }).click();
   	const sheet = page.getByRole('dialog', { name: 'Add item' });
   	await sheet.getByLabel('Title').fill('A new item');
   	await sheet.getByRole('button', { name: 'Add item' }).click();
   	await expect(sheet).toBeHidden();
   	await expect(page.getByText('Item added')).toBeVisible();
   });

   test.describe('without JavaScript', () => {
   	test.use({ javaScriptEnabled: false });
   	test('Add item is its own page, and refuses a blank title', async ({ page }) => {
   		await signIn(page, person);
   		await page.goto('/items/new');
   		await page.getByRole('button', { name: 'Add item' }).click();
   		await expect(page.getByText('Enter a title')).toBeVisible();
   	});
   });
   ```

   Every interactive element is at least 44 × 44 px and text at least 12 px; the kit's `targets.spec.ts` shows how
   to measure them on your pages too. Keep accessible names stable: a rename changes its test in the same change.

   Create what the test needs through the API, never as a fixed account or a literal password: the run's accounts
   come from `ui/e2e/env.ts`. The API limits failed sign-ins per client address and per username, so a test that
   fails a sign-in on purpose takes its own address and fails with a username no other test fails with:

   ```ts
   import { nobody, ownAddress } from './env';

   test.describe(() => {
   	test.use({ extraHTTPHeaders: ownAddress('items: a wrong password') }); // a label no other test uses
   	test('…', async ({ page }) => {
   		/* sign in as nobody() with any password */
   	});
   });
   ```

   For visual baselines add `ui/e2e/visual/items.visual.spec.ts`, captured as `e2e/visual/pages.visual.spec.ts`
   does (fonts loaded, the mouse at 0,0, animations disabled, the caret hidden). `pnpm test:visual` runs it in six
   projects, each layout in both themes (`light` and `dark` at 1280 px, `desktop-light` and `desktop-dark` at 980 px,
   `phone-light` and `phone-dark` at 390 px); run `pnpm test:visual:update`, look at every image and commit them.
   Rewrite a baseline only with the reviewed difference, never to hide a layout change.

## Check

```sh
cd ui && pnpm check && pnpm test:e2e
```

Both pass: `pnpm test:e2e` starts the API built from this checkout and the UI, and runs every end-to-end test: yours,
and the kit's axe, target, palette, shell and no-JS checks. With visual baselines, `pnpm test:visual` passes too. The
pull request says "Deviations from the design: none", or lists each with the owner decision that allows it
(`AGENTS.md`).
