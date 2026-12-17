<!-- tenantkit: generated, do not edit -->
# Patterns: flows and states (product-neutral)

A pattern is a combination of components with a fixed behaviour. Each pattern lists its states, the wording rules, the
no-JS route and the checks. Components are in `COMPONENTS.md`; wording in `DESIGN.md` section 9. P1 to P8 hold in
every tenant; P9 to P15 hold in a tenant that has the feature they describe, and are written in the placeholder terms
of `DESIGN.md` §0.1.

## P1. Record form (add/edit) in a sheet, page as the fallback

| Step                    | With JS                                                                                                                                            | Without JS                                                        |
| ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| Open                    | click `a[data-drawer]` → a `FormSheet` with the same page in embed mode                                                                            | the link navigates to the page                                    |
| Fill                    | fields validate on submit (never while typing); first refused field gets focus                                                                     | same, server-rendered messages                                    |
| Refused                 | field messages + a form summary "Check the fields with a message."                                                                                 | same, on the re-rendered page                                     |
| Failed (offline/server) | sheet stays open, values kept, Alert "Couldn't save. {reason}", same button retries                                                                | page re-renders with the Alert and the values                     |
| Saved                   | sheet closes, list refreshes in place, toast that names the result in the action's own words ("Item added", "Item deleted"; Undo where reversible) | 303 redirect to the list with the toast text carried as a message |
| Cancel                  | closes, no toast, focus returns to the trigger                                                                                                     | link back to the list                                             |

Edge states: the record was deleted by someone else (toast, row removed), the record changed (the conflict sentences
in DESIGN 8.2), the date is in the future or before the subject's start (field message).

The kit's parts:

- **The form page** wraps its form in `FormFrame` (`documentTitle`, and a `chrome` snippet with its `PageHeader` and
  back link, shown only as a page), uses `FormCancel` (`href` of the list: a link as a page, Close in a sheet) and
  submits with `use:enhance={savedAs('Item added')}`: in a sheet a saved result closes it, refreshes the page under it
  and toasts the message; a refusal stays with the page's answer; a failure keeps every value (`failedSave`). `isEmbed`
  says whether the page is in a sheet; `closeDrawer` closes it (Back). `savedAs` also takes `SavedOptions`:
  `{ message, after, inPlace, undo }`. `after` is `'close'` (the default, as with a string), `'follow'` (close and go
  where the action redirected, a fresh page) or `'stay'` (keep the sheet open with the form reset, to add another);
  `inPlace: true` skips the refresh of the page under the sheet, which shows the change itself; `undo` (`SavedUndo`:
  `action`, `data`, `label`, `message`) puts Undo in the toast (P2), which posts that action with that data, then
  refreshes and toasts `message` ("Undone"). Without JavaScript the action redirects to a page that shows `UndoAlert`
  (`message`, `action`, `data`): the saved sentence and an Undo form posting the same action.
- **The shell's sheet:** `AppShell` takes `drawer`, a `DrawerRoutes` from `drawerRoutes(import.meta.glob(...))`, and
  its `DrawerHost` opens a plain click on a `data-drawer` link to one of those pages in a `FormSheet`, the sheet's
  title from the attribute, the page's data from `preloadData` (`DrawerState`, `DrawerLoader`). A `[param]` segment
  matches one path segment and a `(group)` none; a `[param=matcher]` segment matches one the matcher takes, passed as
  `drawerRoutes(pages, { matchers: { name: match } })` from `src/params/<name>.ts` (`DrawerRoutesOptions`,
  `DrawerMatcher`); rest and optional parameters, and a matcher not passed, are refused by name. In a tenant the kit-owned layout lists the kit's own form pages only.
- **A tenant's own list** opens its own form pages in its own `FormSheet`: a click on the Add or Edit link calls
  `preloadData`, then a shallow `goto` that keeps the page's data in `page.state` under the list's own key; while it
  is set the list renders `FormSheet` (`title`, `open`, `onClose={() => history.back()}`) with the form page
  component inside, given that data and `page.form`. Without JS the links go to the pages. The `add-screen` skill
  shows it.

## P2. Destructive action

Row action is a text button ("Remove", "Delete this item"). It reveals an inline confirm card, or an `AlertDialog`:
consequence sentence first, then a destructive button (same word as the trigger) and Cancel. Irreversible and
high-impact (delete a subject) adds a second step: list consequences, then type the name and tick the box. Reversible
changes use Undo in a toast instead of a confirm. After confirm: toast "Removed" (+ Undo if reversible). Last-manager
and access rules are enforced by the server and stated in the UI where they apply (DESIGN 8.6). In the kit: Disable and
Enable a user are direct, with Undo; Revoke an access token and Unlink single sign-on for a user ask first, in an
`AlertDialog` with JS and on the page without. A save or a confirm answered 404 (the item was deleted elsewhere while
the form was open) shows the Not found page, in a sheet or not: retrying cannot help, so it is not `failedSave`'s
"try again", which stays for a server error or a lost connection.

## P3. Toast outcomes

One toast at a time, bottom, above the tab bar; a new toast replaces the old one. Success 6 s; failure with "Try again"
9 s (`role="alert"`, `toast.failure`). Verbs are the same as the button that caused it. A toast never carries the only
copy of an error that needs reading in a sheet (that is the Alert).

## P4. Filters and selection

ToggleGroup chips filter a list (item kinds, an export's modules, a status). Pressed chips are the selection; with
nothing pressed, the list is unfiltered. Without JS each chip is a link or a checkbox in a GET form, so the filter
lives in the URL. The list below the chips always says what it shows; an empty result is an invitation (one sentence +
the action that fills it), never a blank area.

## P5. Lists and time

- Time-ordered lists (a history, a module's items) are grouped by day; each row is a link to the edit route and opens
  the Edit sheet with JS.
- "Older" is a link at the end of the list (a plain navigation without JS). The newest page is always first.
- Grouped records (items by a shared date or stage) use disclosure cards (`Collapsible`); the current group is open.
- Times display in the viewer's zone; the data layer stores UTC.

## P6. Page states (every page)

Normal, empty (an invitation), module off, not found (one page for unknown/no access/wrong role), can't reach the
server (503, session kept, "Try again"), loading (the shell and navigation render first; a page never blocks them).
Pages outside the shell (sign in, set password, 404, 503) have their own copies of the states.

## P7. Authentication

Sign in (`LoginScreen`): one username field, one password field, one message for any wrong credential, username kept,
password cleared; rate limit message fixed; no show-password toggle, no forgot-password link. Set password (invite,
reset, or an administrator's Reset password page): new + confirm (`SetPasswordForm`), at least `MIN_PASSWORD_LENGTH`
characters (16 in the kit; the source's 12 is below the kit's identity floor), mismatch on the confirm field
(`passwordProblem` gives the first problem, a `PasswordProblem`, in the fixed sentences "Use at least 16 characters" and
"The passwords do not match"); expired, used and unknown links share one message with the validity period. Sign out is
a POST that clears the local session even when the API is unreachable.

## P8. Theme

Change theme opens a RadioGroup sheet (`ThemeSheet`: Light, Dark, Auto); the choice applies immediately and persists
(cookie + local store); Done closes. Auto follows the device live. Details: DESIGN 7.

## P9. Switch subject

In an app with several subjects: the header button opens a sheet with one row per subject; choosing one saves the
choice and returns to the same module for that subject (allow-listed return target, default Home). Many subjects: a
"Find a [subject]" field. No back links on module pages. Its no-JS route is a page listing the subjects (DESIGN 4.1).

## P10. Access and roles

Roles split what a person may do (in the source: a manager role, a contributor role, and an administrator on a
separate surface). Controls that a role cannot use are not shown (not disabled), with a one-sentence explanation where
the absence would confuse ("Ask a manager to add one."). The server enforces everything; the UI hides. In the kit:
Users and Roles appear for a person whose roles grant `tenantkit_users:read`, and every change is checked by the API.

## P11. Reference data and charts

A chart always has its data table in a `Collapsible`, a one-line source with retrieval date, a neutral "not scored"
reason for out-of-range values, and no judgement wording (DESIGN 9.5). Reference data never says a person is behind,
late, normal or at risk.

## P12. Export (PDF)

Module picker (ToggleGroup chips: switched-on modules ticked, switched-off ones unticked in a separate disclosure
"Switched off for this [subject]"), a start and end date (default: the last 30 days), one primary "Download PDF".
Refusals mirror the server: the start is before the subject's start date, the range is longer than 93 days, nothing is
selected. A failure shows the Alert "The PDF cannot be made right now, try again in a moment" and keeps the selection.
The PDF follows `COMPONENTS.md` §13, with no meaning carried by colour alone.

## P13. Notification settings

A page (not a sheet) with one section per channel the server supports: for example Web Push (explains when it is not
configured on the server) and a topic-based push service (topic and server in monospace, "New topic" replaces the
topic and says to subscribe again, a plain statement of how long the service keeps a message and what it holds). When
no channel is configured the page says where reminders still appear. There is no inbox and no unread dot.

## P14. Admin

A separate sign-in surface with no tabs, no subject pages and no link from the app; it never shows subjects, their
names or any count. List with a status filter (ToggleGroup chips, links without JS); "Create member", "New link" and
"Enable" are form POSTs (a sheet with JS). An invite or reset link is shown once in a selectable read-only field
("One-time link"), with a note to copy it now and hand it over by a trusted channel, and it states how long it lasts
(in the source: reset 1 hour, invite 72 hours, single use). "Disable" is a destructive confirm (P2); a member who is
the only active manager of any subject cannot be disabled and the server says why. In the kit, user administration
lives inside the app at `/admin/users` and `/admin/roles` (`UsersScreen`, `RolesScreen`), for the roles that grant it
(a tenant may switch these screens off); with single sign-on a user's identity is unlinked or changed there too;
an access token is shown once with a copy action (`AccessTokensScreen`).

## P15. Offline changes and the sync sheet

For a tenant with `ui.offline`. A screen under the `(offline)` route group saves to the device first and sends later
(`DESIGN.md` §8.2, second table; principle 4's exception for JavaScript). `SyncStatus` in the header (`COMPONENTS.md`
§19) opens `SyncSheet` (`open` binds; `outbox`, `store`, `names`, `updateReady`, `onUpdate`), a sheet titled "Sync".

| Part                  | Content                                                                                                                         |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Waiting entry         | the display name from `names` (the method's own name when it has none) and its age; no actions                                  |
| Group                 | entries that share a group, a state and a refusal are one row with a `Badge` "N changes"; its actions act on all of them        |
| Refused entry         | the refused sentence of `DESIGN.md` §8.2, then "Discard" and "Copy details"                                                     |
| Stuck entry           | the stuck sentence, then "Try again", "Discard" and "Copy details"; a stuck entry blocks the entries behind it                  |
| Update ready          | a button "Update ready", only when `updateReady`; `onUpdate` applies the waiting update                                         |
| Storage not persisted | "The browser may remove unsent changes", only when the outbox reports storage as not persisted                                  |
| Loading, unreadable   | a spinner while reading; if the entries cannot be read, the alert "Couldn't read what is saved on this phone." with "Try again" |
| Nothing to show       | "Nothing is waiting to be sent." (only after a successful read)                                                                 |

- **Discard** asks first, in an `AlertDialog` (P2): the title names the change, and for a group row its count ("N
  changes"), the consequence sentence follows, then "Discard" (the word of the button that opened it) and "Keep it".
  It removes exactly the entries the row showed. Afterwards focus moves to the sheet's title. Nothing is dropped
  without the person.
- **Copy details** copies plain text: the display name, the procedure, the created time, the state, and the refusal's
  name and field. Never the request body. "Copied" or "Couldn't copy" appears beside the button; a failed Discard or Try again says "Couldn't discard" or "Couldn't try again" the same way.
- **Try again** asks the outbox to send a stuck entry again; the status and the list follow the outbox.
- **Without JavaScript** an `(offline)` screen shows "This screen needs JavaScript" and nothing else; the sync page is
  one of them.
- **Offline shell notices:** "You are offline"; "Sign in needs a connection" when no one has signed in on the device.
