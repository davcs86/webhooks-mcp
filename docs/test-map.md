# Legacy test map (spec §9.3)

This is the table spec §9.3 asks for: "a table in the PR mapping every test of the old suite to its new test". It
covers all 183 legacy Python tests on webhooks-mcp `origin/main` (`d1d0948`; `tests/` and `src/` are identical to the
golden revision `c425368`). Each test is listed by its exact name, once. A parametrized test counts once, and its cases
are named in the note where they matter.

## How to read it

- **New home** is one of these:
  - a Go test, as `path::TestName` (or `path::TestName/subtest`);
  - a golden file together with the test that replays it;
  - `replaced (§4.2)`: the static `MCP_AUTH_KEY` modes, which spec §4.2 replaces with the kit's settings;
  - `exception`: a row of the plan's Golden exceptions table (the only allowed differences, owner-approved);
  - `dropped`, with the basis in the note (Python-only properties).
- **Paths:**
  - `api/…` is the `kit` branch of webhooks-mcp.
  - `kit/go/…` is the kit module `github.com/davcs86/homelab-tenant-kit/go` at the version `go.mod` pins (`go/v1.1.0`
    from its tag on); the kit tests cited from homelab-tenant-kit#28 are in it from that merge on.
  - `goldens/…` is `testdata/goldens/…`. `goldens/<v>/x.json` means the file under all five protocol-version directories
    (`2024-11-05`, `2025-03-26`, `2025-06-18`, `2025-11-25`, `2026-07-28`).
- **The replaying tests:**
  - `TestEveryToolGoldenReproduced` and `TestMCPConnectionCapGolden` are in `api/cmd/webhooks-mcp-api/tools_test.go`.
  - `TestEveryHTTPGoldenReproduced` is in `api/cmd/webhooks-mcp-api/goldens_test.go`.
  - `TestIngestGoldens` is in `api/internal/ingest/handler_test.go`.
- **Bases for replacements, exceptions and drops:**
  - **Static mode (replaced).** The static `MCP_AUTH_KEY` and the `static` and `static+oauth` modes are gone, because spec §4.2
    replaces C4 (`AUTH_MODE=oauth`, `OAUTH_*`) with the kit's env (`MCP_OAUTH_ISSUER`, `MCP_OAUTH_RESOURCE`,
    `OIDC_ISSUER`, `INTERNAL_API_TOKEN`). The kit authenticates MCP callers by OAuth, plus optional personal access
    tokens. Spec §4.3.2 is *not* the basis: it is the "no usable account" 403.
  - **Golden exceptions.** A row of the plan's "Golden exceptions (the only allowed differences)" table.
  - **Python-specific.** A behaviour of Python or the Python SDK that has no runtime equivalent in Go.
- Every cited test was found by grep, and its body was read to confirm that it asserts the behaviour.

## test_config.py (10)

| Legacy test | New home | Note |
|---|---|---|
| `test_from_env_ok` | `api/cmd/webhooks-mcp-api/serve_test.go::TestDataDirDefaultsToData`; `api/internal/service/config_test.go` (INGEST_BASE_URLS) | `DATA_DIR` unset means `/data`. The `INGEST_BASE_URLS` half was already mapped. |
| `test_data_dir_override` | `api/cmd/webhooks-mcp-api/serve_test.go::TestShutdownWaitsForAnInsertInFlight` | serve runs with `DATA_DIR=<tmp>`, and the test reads the row from `<tmp>/webhooks-mcp.db`. `main_test.go::TestServeRefusesLegacyData` also checks the path under `DATA_DIR`. |
| `test_from_env_errors_name_the_variable` | `api/internal/service/config_test.go::TestIngestBaseURLsErrorsNameTheVariable` | All 9 `INGEST_BASE_URLS` cases are present: unset (`""`), not JSON, no `default`, a list, `""`, `ftp:`, a number, `https://` and `http:///x`. The test also checks that the error never holds the value. The 2 `MCP_AUTH_KEY` cases are dropped (static mode). Serve-level: `serve_test.go::TestServeRefusesABadIngestBaseURLs`. |
| `test_error_never_contains_the_key` | replaced (§4.2) | Static mode: there is no `MCP_AUTH_KEY`. The kit's secret, `INTERNAL_API_TOKEN`, has the same property, pinned by `main_test.go::TestServeRefusesAShortInternalToken`. |
| `test_repr_never_contains_the_key` | replaced (§4.2) | Static mode. Also Python-specific: there is no `Settings.__repr__`. |
| `test_auth_mode_defaults_to_static` | replaced (§4.2) | Static mode. The kit's `AUTH_MODE` is a different variable (`oidc`, `local`, `both`). |
| `test_oauth_modes_parse` | `api/cmd/webhooks-mcp-api/main_test.go::TestServeRefusesTwoIssuers`; `kit/go/mcp/server_test.go::TestNewGuardFollowsTheIdentitySources` | Case `oauth`: the replacement variables are read (`MCP_OAUTH_ISSUER` against `OIDC_ISSUER`), and `serve_test.go`'s `startServe` serves with them. Case `static+oauth` is dropped (static mode). Plan Task 9 calls these cases "replaced, not dropped". |
| `test_issuer_keeps_its_path_verbatim` | `kit/go/mcp/issuer_test.go::TestIssuerRuleMatchesTheSharedFixture` | The fixture (kit `testdata/issuers.json` at `c8ce9e7e5de3`) accepts `https://sso.example.test/realm`. `config.Load` stores strings as given (`kit/go/config/config_test.go::TestLoadTypedFields`). |
| `test_auth_refusals_name_the_variable` | `api/cmd/webhooks-mcp-api/serve_test.go::TestServeRefusesBadOAuthSettingsNamingTheVariable` | Every issuer and resource value legacy refused is refused, naming `MCP_OAUTH_ISSUER` or `MCP_OAUTH_RESOURCE` and never echoing the value. `"https://auth.example/ "` was accepted until homelab-tenant-kit#26. The kit now also accepts loopback `http`: Golden exceptions, "Issuer setting `http://` to a loopback host". The `AUTH_MODE` and `MCP_AUTH_KEY` cases are replaced (static mode). |
| `test_oauth_refusal_never_echoes_the_key` | replaced (§4.2) | Static mode. |

## test_constants.py (2)

| Legacy test | New home | Note |
|---|---|---|
| `test_every_constant_has_a_consumer` | `api/internal/wm/constants_test.go::TestEveryConstantHasAConsumer` | go/ast over `api/`, with tests excluded. It found `DefaultPageSize` dead and removed it: the proto's `py_default` holds the page size. |
| `test_findings_log_states_the_constant_count` | `api/internal/wm/constants_test.go::TestFindingsLogStatesTheConstantCount` | `docs/context-constitution-findings.md` states the Go count (22). |

## test_ingest_app.py (28)

| Legacy test | New home | Note |
|---|---|---|
| `test_typed_post_stores_and_returns_201` | `api/internal/ingest/handler_test.go::TestTypedPostStoresAndReturns201` | |
| `test_source_ip_falls_back_to_socket_peer` | `api/internal/ingest/handler_test.go::TestSourceIPFallsBackToThePeer` | The case with no `X-Forwarded-For` header. |
| `test_invalid_forwarded_for_falls_back_to_peer` | `api/internal/ingest/handler_test.go::TestSourceIPFallsBackToThePeer` | All 6 cases. More are in `xff_test.go::TestXFFTable` and `goldens/ingest/xff_*.json` + `TestIngestGoldens`. |
| `test_valid_forwarded_for_is_stored` | `api/internal/ingest/handler_test.go::TestValidForwardedForIsStored` | All 3 cases. |
| `test_typed_rejects_non_finite_numbers` | `api/internal/ingest/handler_test.go::TestNonFiniteNumbersAre422` | All 4 bodies. |
| `test_minted_rejects_non_finite_numbers` | `api/internal/ingest/handler_test.go::TestNonFiniteNumbersAre422` | All 3 bodies (the minted half). |
| `test_deeply_nested_body_is_422` | `api/internal/ingest/handler_test.go::TestDeeplyNestedBodyIs422` | Also `goldens/ingest/depth_*.json` + `TestIngestGoldens`. |
| `test_lone_surrogate_is_422` | `api/internal/ingest/handler_test.go::TestLoneSurrogateIs422` | |
| `test_payload_stored_compact` | `api/internal/ingest/handler_test.go::TestPayloadStoredCompact` | |
| `test_idempotent_repeat_returns_200_same_id` | `api/internal/ingest/handler_test.go::TestIdempotentRepeatReturns200SameID` | |
| `test_empty_idempotency_key_is_absent` | `api/internal/ingest/handler_test.go::TestEmptyIdempotencyKeyIsAbsent` | |
| `test_idempotency_key_length_cap` | `api/internal/ingest/handler_test.go::TestIdempotencyKeyLengthCap` | Also `goldens/ingest/idempotency_25{5,6}*.json`. |
| `test_typed_rejects_bad_bodies_with_422` | `api/internal/ingest/handler_test.go::TestTypedRejectsBadBodiesWith422` | All 9 bodies. |
| `test_error_does_not_echo_body` | `api/internal/ingest/handler_test.go::TestErrorDoesNotEchoTheBody` | |
| `test_payload_null_is_accepted` | `api/internal/ingest/handler_test.go::TestPayloadNullIsAccepted` | |
| `test_minted_post_stores_whole_body` | `api/internal/ingest/handler_test.go::TestMintedPostStoresTheWholeBody` | |
| `test_minted_accepts_any_json_value` | `api/internal/ingest/handler_test.go::TestMintedAcceptsAnyJSONValue` | |
| `test_unknown_minted_name_is_404` | `api/internal/ingest/handler_test.go::TestUnknownMintedNameIs404` | Also `goldens/ingest/minted_unknown.json`. |
| `test_expired_minted_name_is_404` | `api/internal/ingest/handler_test.go::TestExpiredMintedNameIs404` | |
| `test_minted_rejects_non_json_with_422` | `api/internal/ingest/handler_test.go::TestMintedRejectsNonJSONWith422` | |
| `test_minted_idempotency` | `api/internal/ingest/handler_test.go::TestMintedIdempotency` | |
| `test_body_over_cap_is_413` | `api/internal/ingest/handler_test.go::TestBodyOverCapIs413` | Also `goldens/ingest/cap_plus_one.json`. |
| `test_minted_body_over_cap_is_413` | `api/internal/ingest/handler_test.go::TestBodyOverCapIs413` | The minted path. |
| `test_chunked_body_over_cap_is_413` | `api/internal/ingest/handler_test.go::TestBodyOverCapIs413` | The chunked case. Also `goldens/ingest/chunked_over_cap.json`. |
| `test_healthz` | `api/internal/ingest/handler_test.go::TestHealthzAndOtherRoutes` | Also `goldens/ingest/healthz.json` + `TestIngestGoldens`. |
| `test_mcp_route_absent` | `api/internal/ingest/handler_test.go::TestHealthzAndOtherRoutes` | Also `goldens/ingest/mcp_path.json` + `TestIngestGoldens`. |
| `test_get_hooks_is_405` | `api/internal/ingest/handler_test.go::TestHealthzAndOtherRoutes` | Also `goldens/ingest/get_hooks.json` (with `Allow: POST`) + `TestIngestGoldens`. |
| `test_requests_waiting_for_the_writer_hold_no_parsed_tree` | `api/internal/ingest/handler_test.go::TestRequestsWaitingForTheWriterHoldNoParsedTree` | Both cases (`minted=false` and `minted=true`), with the same 60 MB ceiling. |

## test_jwks.py (18)

The verifier is the kit's (`kit/go/mcp/oauth.go`). The constants sit at `oauth.go:36-40`: skew 60 s, max age 1 h, refetch
60 s, timeout 5 s and body cap 64 KiB. Kit tests pin the skew, max age and refetch. No kit test pins the timeout or the
body cap.

| Legacy test | New home | Note |
|---|---|---|
| `test_first_key_fetches_discovery_then_jwks` | `kit/go/mcp/oauth_test.go::TestUnknownKidRefetchesOnce`; `kit/go/mcp/oauth_test.go::TestConcurrentUnknownKidsShareOneFetch` | The first token is served after exactly one `/jwks` fetch. Each fetch is one discovery request and one `/jwks` request (2 and 2 after two fetches). `jwks_uri` comes from discovery (`fetchKeys`). |
| `test_cached_key_needs_no_fetch` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestCachedKeyNeedsNoFetch` | Exactly discovery and `/jwks`, once, for two tokens. |
| `test_keys_refresh_after_max_age` | `kit/go/mcp/oauth_test.go::TestIssuerDownWithStaleKeys503` | Past the hour the set is not used (503). Once the issuer is back, the same kid is served again, which needs a refetch. |
| `test_unknown_kid_refetch_is_rate_limited_after_success` | `kit/go/mcp/oauth_test.go::TestUnknownKidRefetchesOnce` | Same steps: no refetch within 60 s, one after 61 s, and no further fetch for unknown kids. |
| `test_retry_after_failure_is_rate_limited` | `kit/go/mcp/oauth_test.go::TestRetryAfterFailureIsRateLimited` | The kit test moves the verifier's clock (homelab-tenant-kit#28). |
| `test_concurrent_lookups_share_one_fetch` | `kit/go/mcp/oauth_test.go::TestConcurrentUnknownKidsShareOneFetch` | The kit's case is a concurrent refetch, not the cold first fetch. Both go through the same single `keyFetch` channel in `key()`. |
| `test_failed_fetch_keeps_a_set_within_max_age` | `kit/go/mcp/oauth_test.go::TestFailedFetchKeepsASetWithinMaxAge` | homelab-tenant-kit#28. |
| `test_expired_set_with_refetch_failing_raises` | `kit/go/mcp/oauth_test.go::TestExpiredSetWithRefetchFailing503` (`down`, `timeout`) | homelab-tenant-kit#28. |
| `test_expired_set_with_refetch_rate_limited_raises` | `kit/go/mcp/oauth_test.go::TestExpiredSetWithRefetchRateLimited503` | homelab-tenant-kit#28; the legacy sequence, step for step. |
| `test_bad_issuer_responses_are_failed_fetches` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestBadIssuerResponsesAreFailedFetches` | All 11 broken answers give 503 through the MCP listener. |
| `test_streamed_response_over_the_cap_stops_reading` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestIssuerBodyOverTheCapIsAFailedFetch` | A key set streamed past 64 KiB gives 503, and the issuer's writes stop well short of the 64 MiB it offers. |
| `test_fetch_timeout_is_a_failed_fetch` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestFetchTimeoutIsAFailedFetch`; `kit/go/mcp/oauth_test.go::TestExpiredSetWithRefetchFailing503/timeout` | The real 5 s timeout: `fetchTimeout` is a kit constant. |
| `test_jwks_uri_on_the_same_origin_is_accepted` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestJWKSURIOnTheSameOriginIsAccepted` | Case `https://AUTH.example/jwks`. The `:443` case needs an issuer on 443; the in-process issuer is on the recorded `:8443`. |
| `test_backward_clock_step_never_extends_the_set` | `kit/go/mcp/oauth_test.go::TestBackwardClockStepNeverExtendsTheSet` | homelab-tenant-kit#28. |
| `test_failed_fetch_logs_one_enumerated_cause` | exception | Golden exceptions, "Key-set fetch failure; log shape": the kit logs no line for a failed fetch (owner, 2026-12-09). |
| `test_fetch_timeout_logs_its_class` | exception | As above. |
| `test_fetch_failure_log_names_no_url` | exception | As above: no line is logged, so none names the URL. Refusal lines hold neither subject nor token (`TestTokenShapesAndRefusalLogs`). |
| `test_cancelled_fetch_is_not_a_failed_fetch` | `kit/go/mcp/oauth_test.go::TestCancelledFetchIsNotAFailedFetch` | homelab-tenant-kit#28. A cancelled caller gets `ErrIssuerUnavailable` where Python raised `CancelledError`, and the refetch window is untouched. |

## test_main.py (17)

| Legacy test | New home | Note |
|---|---|---|
| `test_both_listeners_serve_and_share_the_store` | `api/cmd/webhooks-mcp-api/serve_test.go::TestBothListenersServeAndShareTheStore` | `startServe` requires `/healthz` 200 on both ports. The legacy check of an unauthenticated `/mcp` getting 401 is `goldens/http/refused_none.json` + `TestEveryHTTPGoldenReproduced`. |
| `test_wait_for_event_wakes_across_listeners` | `api/cmd/webhooks-mcp-api/serve_test.go::TestWaitForEventWakesAcrossListeners` | |
| `test_shutdown_with_a_wait_in_flight_is_prompt` | `api/cmd/webhooks-mcp-api/serve_test.go::TestShutdownWithWaitInFlightUnder8s`; `api/internal/tasks/tasks_test.go::TestSweeperEndsWaitsAtShutdown` | |
| `test_run_refuses_to_start_when_store_cannot_open` | `api/cmd/webhooks-mcp-api/serve_test.go::TestServeRefusesADataDirItCannotUse` | A `DATA_DIR` under a file. The refusal names the path: Golden exceptions, "`DATA_DIR` unusable". |
| `test_run_fails_and_closes_store_when_a_port_is_taken` | `api/cmd/webhooks-mcp-api/serve_test.go::TestServeFailsAndClosesTheStoreWhenAPortIsTaken` | Names listener `ingest` and `:9101`. The store is closed: no `-wal` remains. |
| `test_sweep_runs_at_start_and_periodically` | `api/internal/tasks/tasks_test.go::TestListSweepsOnceAtStart`; `api/internal/tasks/tasks_test.go::TestSweeperSweepsPeriodicallyAndLogsFailures` | |
| `test_cli_exits_2_naming_variable_on_bad_env` | `api/cmd/webhooks-mcp-api/serve_test.go::TestServeRefusesABadIngestBaseURLs`; `api/cmd/webhooks-mcp-api/main_test.go::TestUnknownAuthModeIsRefused` | The exit code is now 1, and the tests assert non-zero and the name (plan OQ-10, Resolution 10). Case `MCP_AUTH_KEY` is dropped (static mode). The `AUTH_MODE` case keeps its form (an unknown value is refused, naming the variable), but the variable now means something else (§4.2). |
| `test_cli_exits_2_on_unwritable_data_dir` | `api/cmd/webhooks-mcp-api/serve_test.go::TestServeRefusesADataDirItCannotUse` | Runs as non-root (CI); root ignores the mode. Exit 1, as plan OQ-10 resolved; the path is named, not the variable (Golden exceptions). |
| `test_cli_exits_2_on_missing_data_dir` | exception | Golden exceptions, "`DATA_DIR` missing at start": created, mode 0700 (owner, 2026-12-09). |
| `test_cli_exits_2_on_read_only_data_dir` | `api/cmd/webhooks-mcp-api/serve_test.go::TestServeRefusesADataDirItCannotUse` | As the unwritable case. |
| `test_process_logs_json_lines_never_contain_the_key_and_exits_0_on_sigterm` | `api/cmd/webhooks-mcp-api/serve_test.go::TestLogLinesNeverHoldTokens`; `scripts/contract-smoke.sh` ("docker stop exits 0 within 10 s") | JSON lines with `time`, `level` and `msg`: Golden exceptions, "log shape" (owner, 2026-12-09). The legacy key is replaced (static mode); the kit's tokens never appear. |
| `test_ingest_listener_has_its_own_lower_concurrency_limit` | `api/internal/ingest/handler_test.go::TestAtMost31RequestsInFlight`; `goldens/ingest/connections_3{0,1}_open.json` + `TestIngestGoldens`; `goldens/http/connection_cap.json` + `TestMCPConnectionCapGolden` | Ingest serves 31, then 503. The MCP cap is 200. |
| `test_run_reports_a_failed_startup_sweep_as_store_error` | `api/internal/tasks/tasks_test.go::TestStartupSweepFailureRefusesStart` | The error starts with `startup sweep failed: `. |
| `test_cli_exits_2_when_the_startup_sweep_fails` | `api/internal/tasks/tasks_test.go::TestStartupSweepFailureRefusesStart` | The exit code is 1 (OQ-10). `main.go:96-98` prints the error and exits 1. |
| `test_outcome_line_at_shutdown` | exception | Golden exceptions, "`mcp auth outcomes` count line" (owner, 2026-12-09): it serves the 3-day count before cutover only. |
| `test_outcome_line_is_logged_periodically` | exception | As above. |
| `test_static_mode_logs_no_outcome_line` | replaced (§4.2) | Static mode. |

## test_mcp_app.py (33)

| Legacy test | New home | Note |
|---|---|---|
| `test_list_events_inlines_small_and_truncates_large` | `api/internal/service/service_test.go::TestListEventsInlinesSmallAndTruncatesLarge` | |
| `test_get_event_returns_full_large_payload` | `api/internal/service/service_test.go::TestGetEventReturnsFullLargePayload`; `goldens/<v>/call_get_event_large.json` + `TestEveryToolGoldenReproduced` | The golden pins the exact key set. |
| `test_get_event_unknown_raises_not_found` | `api/internal/service/service_test.go::TestGetEventUnknownIsNotFound`; `goldens/<v>/call_get_event_not_found.json` + `TestEveryToolGoldenReproduced` | |
| `test_list_events_empty_keeps_cursor` | `api/internal/service/service_test.go::TestListEventsEmptyKeepsCursor` | |
| `test_page_size_is_clamped` | `api/internal/service/service_test.go::TestPageSizeIsClamped` | |
| `test_bad_event_name_is_invalid_argument` | `api/internal/service/service_test.go::TestBadEventNameIsInvalidArgument` | All 3 names. |
| `test_wait_clamps_and_never_raises` | `api/internal/service/service_test.go::TestWaitClampsAndNeverRaises` | |
| `test_wait_returns_new_event` | `api/internal/service/service_test.go::TestWaitReturnsNewEvent` | |
| `test_wait_timeout_above_max_is_clamped` | `api/internal/service/service_test.go::TestWaitTimeoutAboveMaxIsClamped` | |
| `test_mint_returns_one_url_per_base` | `api/internal/service/service_test.go::TestMintReturnsOneURLPerBase` | |
| `test_mint_rejects_bad_label` | `api/internal/service/service_test.go::TestMintRejectsBadLabel` | All 5 labels. |
| `test_mint_maps_store_value_error` | `api/internal/service/service_test.go::TestMintMapsTheStoresInvalidName` | |
| `test_list_event_names_counts` | `api/internal/service/service_test.go::TestListEventNamesCounts` | |
| `test_no_authorization_is_401` | replaced (§4.2) | Static mode: the challenge is a bare `Bearer`. The OAuth form is `goldens/http/refused_none.json`. |
| `test_wrong_key_is_401` | replaced (§4.2) | Static mode. The OAuth form is `goldens/http/refused_invalid.json`. |
| `test_non_bearer_scheme_is_401` | replaced (§4.2) | Static mode. The OAuth forms are `goldens/http/refused_{basic,lowercase,double_space,empty_bearer}.json`. |
| `test_correct_key_reaches_mcp` | `goldens/<v>/initialize.json`, `goldens/<v>/tools_list.json` + `TestEveryToolGoldenReproduced`; `api/cmd/webhooks-mcp-api/tools_test.go::TestToolsListMatchesLegacy` | serverInfo, the 5 tool names and the `list_events` properties, reached with a credential (an access token instead of the static key). |
| `test_tool_call_round_trip` | `goldens/<v>/call_list_events_defaults.json` + `TestEveryToolGoldenReproduced` | `structuredContent.events[0].payload` is inline. |
| `test_tool_descriptions_carry_untrusted_notice` | `api/cmd/webhooks-mcp-api/tools_test.go::TestEveryToolDescriptionEndsWithTheNotice` | |
| `test_healthz_needs_no_key` | `goldens/http/healthz.json` + `TestEveryHTTPGoldenReproduced` | |
| `test_hooks_route_absent` | `api/cmd/webhooks-mcp-api/serve_test.go::TestBothListenersServeAndShareTheStore`; `goldens/http/unknown_path.json` + `TestEveryHTTPGoldenReproduced`; `kit/go/mcp/server_test.go::TestOnlyMCPMetadataAndHealthzAreServed` | `POST /hooks` on 9100 gets 404. The kit test checks `/` and other paths with a valid token. |
| `test_wait_non_finite_timeout_is_invalid_argument` | `api/internal/service/service_test.go::TestWaitNonFiniteTimeoutIsInvalidArgument` | All 3 values. |
| `test_wait_non_finite_timeout_over_http_errors_promptly` | `api/cmd/webhooks-mcp-api/tools_test.go::TestWaitNaNStringTimeoutErrorsPromptly`; `goldens/<v>/call_wait_for_event_{nan,infinity}.json` + `TestEveryToolGoldenReproduced` | The quoted `"nan"` is a tool error within 3 s. The `NaN` and `Infinity` tokens are JSON-RPC parse errors (Golden exceptions). |
| `test_huge_after_seq_is_clamped` | exception | Golden exceptions row "Integer argument outside int64" (OQ-4): it is refused now. The refusal is `goldens/<v>/call_list_events_huge_after_seq.json` (an exception in `TestEveryToolGoldenReproduced`). The clamp at the int64 edge is `service_test.go::TestLargestAfterSeqFindsNothing`. |
| `test_list_events_does_not_load_payloads_it_will_not_inline` | `api/internal/store/events_test.go::TestListDoesNotLoadPayloadsItWillNotInline` | |
| `test_wait_for_event_truncates_without_loading_large_payloads` | `api/internal/service/service_test.go::TestWaitForEventTruncatesLargePayloads`; `api/internal/store/events_test.go::TestListTruncatesPayloadsOverTheInlineLimit` | |
| `test_store_list_inlines_only_up_to_the_given_size` | `api/internal/store/events_test.go::TestListInlinesOnlyUpToTheGivenSize` | |
| `test_stored_null_payload_is_returned_not_truncated` | `api/internal/service/service_test.go::TestStoredNullPayloadIsReturnedNotTruncated` | |
| `test_list_event_names_is_capped` | `api/internal/store/events_test.go::TestNamesAreCapped` | |
| `test_wait_timeout_default_is_the_maximum` | `goldens/<v>/tools_list.json` + `TestEveryToolGoldenReproduced`; `api/cmd/webhooks-mcp-api/tools_test.go::TestToolsListMatchesLegacy` | The `timeout_s` default 25 equals the 25 s maximum named in the description. |
| `test_minted_flow_end_to_end` | `api/internal/ingest/handler_test.go::TestMintedFlowEndToEnd` | |
| `test_store_marks_rows_it_did_not_inline` | `api/internal/store/events_test.go::TestListMarksRowsItDidNotInline` | |
| `test_payload_truncated_follows_the_threshold_the_store_used` | `api/internal/service/service_test.go::TestPayloadTruncatedFollowsTheInlineLimit`; `api/internal/store/events_test.go::TestTruncationFollowsTheLimitPassed` | |

## test_mcp_auth.py (24)

| Legacy test | New home | Note |
|---|---|---|
| `test_static_mode_has_no_metadata_route` | replaced (§4.2) | Static mode. |
| `test_ingest_has_no_metadata_route` | `goldens/ingest/unknown_path.json`, `goldens/ingest/mcp_path.json` + `TestIngestGoldens` | Every unmatched path gets 404 (`handler.go` `route`). The metadata path itself is not sent. |
| `test_metadata_body` | `goldens/http/metadata.json` + `TestEveryHTTPGoldenReproduced` | Compared byte for byte, with `cache-control` and `vary`. Mode `static+oauth` is dropped (static mode). |
| `test_no_credentials_is_401_with_resource_metadata` | `goldens/http/refused_none.json` + `TestEveryHTTPGoldenReproduced` | The replay's `Host` is the test listener, yet the challenge still names `wm.example`, so the URL comes from the configuration and not from `Host`. |
| `test_malformed_header_is_401_without_error` | `goldens/http/refused_{basic,empty_bearer,double_space,two_words,lowercase}.json` + `TestEveryHTTPGoldenReproduced` | Case `bearer KEY` is dropped (static mode). Case `bearer TOKEN` is `refused_lowercase`. |
| `test_non_ascii_header_is_401` | `goldens/http/refused_non_ascii.json` + `TestEveryHTTPGoldenReproduced` | |
| `test_two_authorization_headers_is_401` | `goldens/http/refused_repeated.json` + `TestEveryHTTPGoldenReproduced` | |
| `test_refused_token_is_401_invalid_token` | `goldens/http/refused_wrong_audience.json`, `goldens/http/refused_invalid.json` + `TestEveryHTTPGoldenReproduced` | |
| `test_valid_token_reaches_mcp_with_or_without_sub` | `goldens/http/served_scope_string.json` + `TestEveryHTTPGoldenReproduced`; `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs/no_sub` | With `sub`: served. Without: 401, Golden exceptions "Token without `sub`" (owner, 2026-12-09). |
| `test_token_without_scope_is_403` | `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs` (`another scope only`, `no scp`, `scp a string`) | Another scope only and no `scp` get 403 `insufficient_scope`. A string `scp` gets 401: Golden exceptions (owner, 2026-12-09). |
| `test_metadata_lists_advertised_scopes` | `goldens/http/metadata.json` + `TestEveryHTTPGoldenReproduced`; `api/cmd/webhooks-mcp-api/main_test.go::TestMCPAsksForTheGroupsScope` | |
| `test_token_lacking_openid_or_profile_or_groups_is_403` | `goldens/http/refused_no_groups_scope.json` + `TestEveryHTTPGoldenReproduced`; `kit/go/mcp/oauth_test.go::TestMissingScope403` | Case `groups` is mapped. Cases `openid` and `profile` are dropped by the Golden exceptions row OQ-9: they are now served (`refused_no_{openid,profile}` replay as `served_scope_string`). |
| `test_no_reader_group_is_served_and_counted` | `goldens/http/served_no_reader_group.json` + `TestEveryHTTPGoldenReproduced`; `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs/groups_a_string` | No reader group: 403 no usable account (Golden exceptions, §4.3.2). Malformed `groups`: 401, and no count line (Golden exceptions, owner, 2026-12-09). |
| `test_outcome_line_holds_counts_only` | exception | Golden exceptions, "`mcp auth outcomes` count line". |
| `test_static_key_is_not_counted` | replaced (§4.2) | Static mode. |
| `test_issuer_down_and_no_key_is_503` | `goldens/http/refused_down.json` + `TestEveryHTTPGoldenReproduced`; `kit/go/mcp/oauth_test.go::TestIssuerDownWithStaleKeys503` | The golden pins the status and body. The kit test asserts that a 503 carries no challenge. |
| `test_static_key_still_works_while_issuer_down` | replaced (§4.2) | Static mode. |
| `test_default_verifier_never_contacts_the_issuer_at_start` | `api/cmd/webhooks-mcp-api/main_test.go::TestMCPRefusesMissingAndInternalCredentials`; `api/cmd/webhooks-mcp-api/main_test.go::TestMCPAsksForTheGroupsScope` | The issuer `sso.example.test` is unreachable. A request without a token gets 401 and the metadata is served. Mode `static+oauth` is dropped (static mode). |
| `test_refusals_log_mode_and_reason_only` | `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs`; `kit/go/mcp/oauth_test.go::TestFailedFetchKeepsASetWithinMaxAge` | One `mcp: request refused` line with `reason` (`missing`, `invalid`, `scope`), never the subject or token. The new-kid-while-the-issuer-is-down 401 is the kit test. |
| `test_expired_key_set_with_issuer_down_is_503` | `kit/go/mcp/oauth_test.go::TestIssuerDownWithStaleKeys503`; `goldens/http/refused_down.json` + `TestEveryHTTPGoldenReproduced` | |
| `test_issuer_unavailable_is_logged` | `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs/issuer_down` | `reason` `issuer_unavailable`, 503. |
| `test_static_mode_logs_no_refusal` | replaced (§4.2) | Static mode. |
| `test_unexpected_library_error_in_fetch_is_503` | `kit/go/mcp/oauth_test.go::TestPanickingKeyFetchReleasesTheKeys`; `goldens/http/refused_down.json` + `TestEveryHTTPGoldenReproduced` | A panicking fetch is `ErrIssuerUnavailable`, which the guard answers as 503 `issuer unavailable` (as the golden shows). |
| `test_static_mode_duplicate_authorization_last_wins` | replaced (§4.2) | Static mode. |

## test_store.py (38)

| Legacy test | New home | Note |
|---|---|---|
| `test_insert_assigns_increasing_seq_and_uuid` | `api/internal/store/events_test.go::TestInsertAssignsIncreasingSeqAndUUID` | |
| `test_idempotency_key_returns_original` | `api/internal/store/events_test.go::TestIdempotencyKeyReturnsOriginal` | |
| `test_same_key_under_another_name_is_a_new_event` | `api/internal/store/events_test.go::TestSameKeyUnderAnotherNameIsANewEvent` | |
| `test_concurrent_same_key_makes_one_row` | `api/internal/store/events_test.go::TestConcurrentSameKeyMakesOneRow` | |
| `test_get_returns_event_or_none` | `api/internal/store/events_test.go::TestGetReturnsEventOrNone` | |
| `test_insert_returns_metadata_without_payload` | `api/internal/store/events_test.go::TestInsertReturnsMetadataWithoutPayload` | |
| `test_list_is_cursor_paginated` | `api/internal/store/events_test.go::TestListIsCursorPaginated` | |
| `test_names_counts_sorted_by_name` | `api/internal/store/events_test.go::TestNamesCountsSortedByName` | |
| `test_wait_returns_immediately_when_events_exist` | `api/internal/service/service_test.go::TestWaitReturnsImmediatelyWhenEventsExist` | Waiting moved from the store to the service. |
| `test_wait_wakes_on_insert` | `api/internal/service/service_test.go::TestWaitWakesOnInsert` | |
| `test_wait_times_out_empty` | `api/internal/service/service_test.go::TestWaitTimesOutEmpty` | |
| `test_wait_ignores_other_names` | `api/internal/service/service_test.go::TestWaitIgnoresOtherNames` | |
| `test_mint_name_shape_and_activity` | `api/internal/store/events_test.go::TestMintNameShapeAndActivity` | |
| `test_unknown_minted_name_is_inactive` | `api/internal/store/events_test.go::TestUnknownMintedNameIsInactive` | |
| `test_sweep_drops_expired_and_trims_per_name` | `api/internal/store/events_test.go::TestSweepDropsExpiredAndTrimsPerName` | |
| `test_sweep_drops_expired_minted_urls` | `api/internal/store/events_test.go::TestSweepDropsExpiredMintedURLs` | |
| `test_event_name_validation` | `api/internal/store/events_test.go::TestEventNameValidation` | |
| `test_name_and_suffix_caps_are_read_at_call_time` | `api/internal/store/events_test.go::TestNameAndSuffixCapsComeFromOptions` | "Read at call time" becomes "taken from `Options`" (plan, Preservation inventory, Constants row). |
| `test_open_fails_when_parent_is_not_a_directory` | `api/internal/store/events_test.go::TestOpenFailsWhenParentIsNotADirectory` | |
| `test_open_fails_on_unwritable_path` | `api/internal/store/events_test.go::TestOpenFailsOnUnwritablePath` | Skipped as root, as the legacy test is. |
| `test_payload_bytes_counts_utf8_bytes` | `api/internal/store/events_test.go::TestPayloadBytesCountsUTF8Bytes` | |
| `test_open_requires_wal` | `api/internal/store/events_test.go::TestOpenRequiresWAL` | `store.Open` now refuses a database not in WAL mode, as the legacy store did. |
| `test_unopened_store_raises_clear_error` | replaced (Go types) | There is no unopened store in Go: an `*Events` comes only from `store.Open`, which fails or returns an open store. |
| `test_mint_rejects_label_that_makes_invalid_name` | `api/internal/store/events_test.go::TestMintRejectsLabelThatMakesInvalidName` | |
| `test_sweep_keeps_rows_exactly_at_ttl` | `api/internal/store/events_test.go::TestSweepKeepsRowsExactlyAtTTL` | |
| `test_cancelled_insert_does_not_break_single_writer` | `api/internal/store/events_test.go::TestCancelledCallerStillCompletesItsInsert` | |
| `test_waiter_woken_when_inserting_task_cancelled_after_commit` | `api/internal/service/service_test.go::TestWaiterWokenWhenTheInsertingCallerIsCancelled` | |
| `test_failed_sweep_rolls_back_partial_deletes` | `api/internal/store/events_test.go::TestFailedSweepRollsBackPartialDeletes` | |
| `test_open_keeps_sqlite_temp_files_in_memory` | `api/internal/store/events_test.go::TestDatabaseIsWALWithMemoryTempAndIncrementalVacuum` | `temp_store` is 2. |
| `test_close_waits_for_an_in_flight_insert_of_a_cancelled_caller` | `api/internal/store/events_test.go::TestCancelledCallerStillCompletesItsInsert`; `api/cmd/webhooks-mcp-api/serve_test.go::TestShutdownWaitsForAnInsertInFlight` | |
| `test_per_name_cap_holds_on_insert_without_sweep` | `api/internal/store/events_test.go::TestPerNameCapHoldsOnInsertWithoutSweep` | |
| `test_global_byte_budget_evicts_oldest_first` | `api/internal/store/events_test.go::TestGlobalByteBudgetEvictsOldestFirst` | |
| `test_budget_charges_a_fixed_overhead_per_row` | `api/internal/store/events_test.go::TestBudgetChargesAFixedOverheadPerRow` | |
| `test_newest_event_survives_even_when_larger_than_budget` | `api/internal/store/events_test.go::TestNewestEventSurvivesEvenWhenLargerThanBudget` | |
| `test_running_total_tracks_real_sum` | `api/internal/store/events_test.go::TestRunningTotalTracksRealSum` | |
| `test_failed_insert_leaves_running_total_unchanged` | `api/internal/store/events_test.go::TestFailedInsertLeavesRunningTotalUnchanged` | |
| `test_new_database_uses_incremental_auto_vacuum` | `api/internal/store/events_test.go::TestDatabaseIsWALWithMemoryTempAndIncrementalVacuum` | `auto_vacuum` is 2. |
| `test_sweep_returns_freed_pages_to_the_filesystem` | `api/internal/store/events_test.go::TestSweepReturnsFreedPagesToTheFilesystem` | |

## test_token_verifier.py (13)

| Legacy test | New home | Note |
|---|---|---|
| `test_valid_token_maps_to_access_token` | `kit/go/mcp/oauth_test.go::TestOAuthTokenListsReports`; `goldens/http/served_scope_string.json` + `TestEveryHTTPGoldenReproduced` | A valid token is served. The SDK's `AccessToken` fields (`client_id`, `resource`, `expires_at`) are Python-specific and have no kit equivalent. |
| `test_refused_tokens_are_none` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestRefusedTokens` | All 18 shapes get 401 through the MCP listener. |
| `test_both_typ_spellings_accepted` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestAcceptedTokenShapes` | `at+jwt`, `AT+JWT` and `application/at+jwt` are served. |
| `test_clock_skew_is_tolerated` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestAcceptedTokenShapes` | `exp` 59 s past, `nbf` and `iat` 59 s ahead: served. |
| `test_aud_list_containing_the_resource_is_accepted` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestAcceptedTokenShapes` | Served. |
| `test_bad_signature_is_refused` | `kit/go/mcp/oauth_test.go::TestOAuthTokenChecks/signature` | |
| `test_unknown_kid_is_refused_when_a_key_is_cached` | `kit/go/mcp/oauth_test.go::TestUnknownKidRefetchesOnce`; `goldens/http/refused_unknown_kid.json` + `TestEveryHTTPGoldenReproduced` | With `k1` held, `k2` gets 401 without a refetch. |
| `test_unknown_kid_with_no_key_cached_raises` | `goldens/http/refused_down.json` + `TestEveryHTTPGoldenReproduced` | A fresh server with the issuer down gets 503 `issuer unavailable`. |
| `test_refused_before_any_fetch` | `api/cmd/webhooks-mcp-api/verifier_test.go::TestRefusedBeforeAnyFetch`; `goldens/http/refused_empty_bearer.json` | With the issuer down and no key held, a fetch would give 503: each malformed token gets 401. |
| `test_scopes` | `kit/go/mcp/oauth_test.go::TestMalformedScpRefused`, `TestOAuthTokenChecks` | The list and the `scope` fallback are covered. A malformed `scp` gets 401: Golden exceptions (owner, 2026-12-09). |
| `test_groups` | `kit/go/mcp/oauth_test.go::TestAnAbsentGroupsClaimIsUnknown`; `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs/groups_a_string` | Absent, null and `[]` are covered. A malformed claim gets 401: Golden exceptions (owner, 2026-12-09). |
| `test_missing_or_non_string_sub_and_client_id_are_empty` | `api/cmd/webhooks-mcp-api/goldens_test.go::TestTokenShapesAndRefusalLogs/no_sub` | A missing or non-string `sub` gets 401: Golden exceptions "Token without `sub`" (owner, 2026-12-09). `client_id` is not read. |
| `test_auth_modules_do_not_import_the_store` | dropped | Python-specific (`sys.modules`). The property holds by construction: the verifier is in the kit module, which cannot import the tenant's `api/internal/store`. |

## Gaps

None. Every legacy test maps to a test or golden here or in the kit, is replaced by spec §4.2, or is a row of
the plan's Golden exceptions table.

## Totals

| File | Tests | Mapped | Replaced | Exception | Dropped |
|---|---|---|---|---|---|
| test_config.py | 10 | 6 | 4 | 0 | 0 |
| test_constants.py | 2 | 2 | 0 | 0 | 0 |
| test_ingest_app.py | 28 | 28 | 0 | 0 | 0 |
| test_jwks.py | 18 | 15 | 0 | 3 | 0 |
| test_main.py | 17 | 13 | 1 | 3 | 0 |
| test_mcp_app.py | 33 | 29 | 3 | 1 | 0 |
| test_mcp_auth.py | 24 | 18 | 5 | 1 | 0 |
| test_store.py | 38 | 37 | 1 | 0 | 0 |
| test_token_verifier.py | 13 | 12 | 0 | 0 | 1 |
| **All** | **183** | **160** | **14** | **8** | **1** |
