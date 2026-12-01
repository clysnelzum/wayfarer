# Wayfarer

Wayfarer is a local, read-only Go proxy for information visible in an authenticated LinkedIn browser session. It exposes a versioned HTTP/JSON API while keeping LinkedIn authentication in Chrome. It does not read, export, store, or relay LinkedIn cookies.

## Run

Requires Go 1.24+ and a Chrome instance with an active LinkedIn session and local remote debugging enabled. Wayfarer connects directly to Chrome over CDP; it does not need the Chrome DevTools MCP server at runtime.

1. In Chrome 144+, enable **Remote debugging** at `chrome://inspect/#remote-debugging`. Use the browser-level WebSocket URL for that instance and approve the connection in Chrome if prompted.
2. Run the compiled `wayfarer` binary:
   - **Strict API Mode**: Set `WAYFARER_API_TOKEN` to a random secret of at least 32 characters (or use `-api-token`). All `/v1/*` routes require authentication.
   - **Webapp Dual-Mode**: Run with no `WAYFARER_API_TOKEN` (or pass `-allow-public` / `WAYFARER_ALLOW_PUBLIC=true`). This enables anonymous public browsing (e.g. public searches, profiles, companies) while authenticated private endpoints require LinkedIn login via redirect and in-memory validated session tokens, plus loopback CORS enabled.
3. Set `WAYFARER_CHROME_WS` to the browser-level loopback WebSocket URL, then run `go run ./cmd/wayfarer`. If `WAYFARER_CHROME_WS` is left unset, Wayfarer will automatically attempt to discover the WebSocket URL from `DevToolsActivePort`.

For regular Chrome on Windows or Linux, the browser-level URL can be assembled from `DevToolsActivePort` in the Chrome user data directory (or auto-discovered if `WAYFARER_CHROME_WS` is unset). If Chrome uses a custom data directory, adjust these examples to point at it:

```powershell
# Windows (PowerShell)
$port, $path = Get-Content "$env:LOCALAPPDATA\Google\Chrome\User Data\DevToolsActivePort" -TotalCount 2
$env:WAYFARER_CHROME_WS = "ws://127.0.0.1:${port}${path}"
# Set WAYFARER_API_TOKEN or run in webapp dual-mode, then:
go run ./cmd/wayfarer
```

```bash
# Linux (bash)
mapfile -t dp < ~/.config/google-chrome/DevToolsActivePort
export WAYFARER_CHROME_WS="ws://127.0.0.1:${dp[0]}${dp[1]}"
# Set WAYFARER_API_TOKEN or run in webapp dual-mode, then:
go run ./cmd/wayfarer
```

Chrome may require approval for a new debugger connection to its default profile. Approval granted to another tool, such as Chrome DevTools MCP, does not automatically grant Wayfarer access. A running Wayfarer instance shares one persistent debugger WebSocket across requests, including concurrent requests. It opens a separate temporary tab per request and does not reconnect when a request is canceled. After a transport failure, the next request may reconnect. Restarting Wayfarer or Chrome may require approval again. For unattended use, start a separate Chrome instance with a dedicated, non-default `--user-data-dir` and a loopback `--remote-debugging-port`, then sign in to LinkedIn there. Do not copy cookies or expose the debugger outside the local machine.

The API listens on `127.0.0.1:8765` by default. Use `-listen` to choose another loopback address or port. To override the embedded LinkedIn JavaScript extractors (`internal/linkedin/scripts/*.js`) on disk without recompiling Go, pass `-scripts-dir <dir>` or set `WAYFARER_SCRIPTS_DIR` (matching `.js` files replace the embedded versions at startup; missing files fall back to the embedded defaults). Additional configuration flags and environment variables include:
- `-allow-public` / `WAYFARER_ALLOW_PUBLIC`: Enables Webapp Dual-Mode when no API token is configured.
- `-cors-origins` / `WAYFARER_CORS_ORIGINS`: Configures allowed CORS origins (defaults to `*` loopback/all when public dual-mode is active).

Protected routes require `Authorization: Bearer <token>` using either `WAYFARER_API_TOKEN` or a validated session token issued by `/v1/auth/login` or `/v1/auth/callback`. For example:

```powershell
Invoke-RestMethod 'http://127.0.0.1:8765/v1/jobs?q=DevOps' `
  -Headers @{ Authorization = "Bearer $env:WAYFARER_API_TOKEN" }
```

## Authentication & Request Validation Flow

Wayfarer supports both the static `WAYFARER_API_TOKEN` and short-lived HMAC-SHA256-signed API session tokens (`wf_tok_...`, 24-hour TTL, 5-minute validation TTL) bound to a validated LinkedIn browser session:

1. **Login / Redirect (`GET /v1/auth/login`, public):**
   - Supports query options such as `?redirect=true`, `?return_to=http://localhost:...`, and `?force_login=true`.
   - Without `?redirect=true`, checks whether Chrome already has an authenticated LinkedIn session (opening an interactive login tab if needed) and returns `200` with `{token, token_type: "Bearer", validated: true, expires_at, account}`, setting the `wayfarer_session` `HttpOnly` cookie.
   - With `?redirect=true`, responds with `302 Found` and `Location: https://www.linkedin.com/login` so browsers or clients can launch LinkedIn login directly.
2. **Callback (`GET /v1/auth/callback`, public):**
   - Validates the active LinkedIn session in Chrome after login completes. Returns `200` with a new validated session token (`wf_tok_...`) and sets the `wayfarer_session` cookie, or `401 auth_required` (including `login_url` in error responses) if LinkedIn login is still incomplete.
3. **Status (`GET /v1/auth/status`, authenticated):**
   - Returns `{authenticated, token_type, validated, expires_at?, account?, login_url?}`. Passing `?live=true` actively revalidates the LinkedIn session in Chrome; expired/invalid session tokens are revoked automatically.
4. **Logout (`POST /v1/auth/logout`, authenticated):**
   - Revokes the presented `wf_tok_...` session token in Wayfarer's in-memory store and returns `{"revoked": true}` without modifying Chrome's LinkedIn session.
5. **Query & Session Validation Middleware:**
   - `withValidatedAuth` allows unauthenticated access only to `/v1/auth/login` and `/v1/auth/callback` (plus public routes in Webapp Dual-Mode). Supports both `Authorization: Bearer` and `wayfarer_session` cookies. On non-auth `/v1/*` routes using a `wf_tok_...` session token, if the 5-minute revalidation window has elapsed, it automatically revalidates against Chrome and returns `401 session_invalid` (revoking the token and providing `login_url`) if LinkedIn authentication is lost.
   - `withGetOnly` enforces `POST`-only on `/v1/auth/logout` and `GET`-only on all other routes (`405 method_not_allowed` otherwise).
   - Route handlers validate query strings strictly, rejecting unknown, duplicate, or out-of-range parameters with `400 invalid_query`.

## HTTP API

All 35 endpoints are documented in the [OpenAPI 3.1.0 contract](docs/openapi.json).

| Route | Response |
| --- | --- |
| `GET /healthz` | `{"status":"ok"}`. Verifies that the API is up, not that Chrome or LinkedIn is reachable. |
| `GET /v1/openapi.json` | Public. Returns the OpenAPI 3.1.0 JSON specification contract for all endpoints. |
| `GET /v1/auth/login` | Public. Validates the LinkedIn session and returns a session token (`AuthTokenResponse`), sets the `wayfarer_session` cookie, or with `?redirect=true` returns a `302` redirect to `https://www.linkedin.com/login`. |
| `GET /v1/auth/callback` | Public. Verifies completed LinkedIn login, sets the `wayfarer_session` cookie, and returns a validated session token (`200`), or `401 auth_required` if not yet signed in. |
| `GET /v1/auth/status` | Reports token and session validation state (`AuthStatusResponse`). Optional `?live=true` forces live validation against Chrome. |
| `POST /v1/auth/logout` | Revokes the active Wayfarer session token and returns `{"revoked": true}`. |
| `GET /v1/me` | Returns the authenticated LinkedIn `ViewerSession` (`authenticated`, `member_id`, `slug`, `name`, `headline`, `profile_url`, `premium`, `url`). |
| `GET /v1/feed` | Personalized feed. Optional `?limit=1..30` for bounded scrolling and `?sort=top\|recent`. Items include `activity_id` when extracted. |
| `GET /v1/posts/{id}` | Single LinkedIn post (`PostDetail`) by numeric ID, URN (`urn:li:activity:...`, `urn:li:ugcPost:...`, `urn:li:share:...`), or post slug, including engagement counts, media URLs, and initial comments. Returns `404 post_not_found` when unavailable. |
| `GET /v1/posts/{id}/comments` | Rendered comments on a post (`PostCommentsResult`). Optional `?limit=1..50` (default 20). Returns `404 post_not_found` when unavailable. |
| `GET /v1/jobs` | Recommended jobs with `items` and visible recommendation `sections`, or keyword search (`?q=...&page=...`) and recommendation **Show all** (`?source=preferences\|profile_match`). |
| `GET /v1/jobs/locations` | LinkedIn location autocomplete (`?q=...`). Pass the returned `id` as `geo_id` in job or people search. |
| `GET /v1/jobs/companies` | LinkedIn job-search company autocomplete (`?q=...`). Pass returned organization IDs as `company_id` or `company_ids`. |
| `GET /v1/jobs/tracker` | Tracked jobs from `/jobs-tracker/` (`JobTrackerResults`). Optional `?stage=applied\|saved\|interview\|archived` (default `saved`) and `?page=1..20` (default 1). |
| `GET /v1/jobs/{id}` | Job posting detail (`Job`) including description, `description_blocks`, metadata, `application_activity`, and `related_jobs`. |
| `GET /v1/search/people` | Public people-search results (`?q=...&page=1..100`) with optional `current_company_id` and `geo_id` filters. |
| `GET /v1/search/companies` | Public company-search results (`?q=...&page=1..100`). |
| `GET /v1/search/posts` | Post search (`?q=...&page=1..100`) with optional `sort=relevance\|date` and `date_posted=past-24h\|past-week\|past-month`. |
| `GET /v1/search/schools` | School search (`?q=...&page=1..100`). |
| `GET /v1/search/groups` | Group search (`?q=...&page=1..100`). |
| `GET /v1/search/events` | Event search (`?q=...&page=1..100`). |
| `GET /v1/search/all` | Blended cross-vertical search (`?q=...&page=1..100`). |
| `GET /v1/profiles/{slug}` | Personal profile (`Profile`): top card, `about`, `top_skills`, `featured`, `activity`, `experience`, `education`, `certifications`, `skills`, `languages`, `projects`, `volunteering`, `publications`, `honors`, `recommendations`, and `interests` when visible. |
| `GET /v1/profiles/{slug}/details/{section}` | Partial rendered rows (`ProfileDetails`) for any of the 17 detail sections: `experience`, `education`, `skills`, `certifications`, `projects`, `recommendations`, `interests`, `languages`, `volunteering`, `volunteering-experiences`, `publications`, `honors`, `courses`, `organizations`, `patents`, `test-scores`, or `causes`. |
| `GET /v1/profiles/{slug}/contact-info` | Personal profile's contact-info overlay (`ProfileContactInfo`): email, phone, IM, address, birthday, `connected_since`, websites, handles, and rendered sections. |
| `GET /v1/profiles/{slug}/posts` | Recent posts from a personal profile's activity timeline (`EntityPostsResult`). Optional `?limit=1..30` (default 10). |
| `GET /v1/companies/{slug}` | Company profile (`Company`): `id`, top-card badges/counts, `ranking_label`, overview details, `highlights`, `workplace_policy`, `commitments`, `locations`, `affiliated_pages`, and `similar_pages`. |
| `GET /v1/companies/{slug}/jobs` | Partial recent jobs shown on a company page (`?page=1..9`). |
| `GET /v1/companies/{slug}/people` | Company People tab (`CompanyPeopleResults`): associated member counts, demographic `insights`, and visible employee `people` cards. Optional `?q=...` keyword filter. |
| `GET /v1/companies/{slug}/posts` | Recent posts from a company page's posts timeline (`EntityPostsResult`). Optional `?limit=1..30` (default 10). |
| `GET /v1/notifications` | Rendered notification cards for the signed-in account (`NotificationsResult`). Optional `?limit=1..50` (default 20). |
| `GET /v1/network/connections` | 1st-degree connections (`ConnectionsResult`). Optional `?limit=1..50` (default 20). |
| `GET /v1/network/invitations` | Pending network invitations (`InvitationsResult`). Optional `?direction=received\|sent` (default `received`) and `?limit=1..50` (default 20). |
| `GET /v1/messaging/conversations` | Read-only conversation summaries from LinkedIn messaging (`ConversationsResult`). Optional `?limit=1..50` (default 20). |
| `GET /v1/schools/{slug}` | School profile About page (`School`) including `alumni_count`, `followers_label`, overview metadata, and `description`. Returns `404 school_not_found` when unavailable. |

For service integrations, use the [OpenAPI contract](docs/openapi.json). A `slug` is the segment after `/in/`, `/company/`, or `/school/` in a LinkedIn URL, not a display name or a full URL. Optional profile, company, and school fields are omitted when unavailable. The service is loopback-only; remote consumers should use an authenticated HTTPS gateway rather than exposing Chrome's debugger or sharing its endpoint.

Feed cards include an opaque `id`, optional `activity_id`, rendered `text`, and a separate `content` body. Author, permalink, relative publication label, hashtags, media, exact engagement counts, and a sponsored marker are returned when detected. `has_more` is only present when there is evidence of more cards; it is not a continuation token. `load_status` distinguishes the initial batch, reaching the requested limit, hitting the time/load budget, seeing no more controls, and a load that did not advance. Requests start fresh and may return fewer items than requested. Media URLs can expire.

### Job recommendations, search, and detail

Omit `limit` to read only the initial recommendation panels. When `limit` is supplied, `recommendation_status` reports `limit_reached`, `no_more_observed`, or `budget_reached`. The latter two can return fewer items than requested. The proxy scrolls the ordinary recommendations view without opening recent searches or making any changes to listings. When a section has an identifiable native **Show all** link, it includes a `source` value. Request that source separately to run its personalized search; this is not equivalent to an ordinary keyword search. A missing section can return `404 recommendation_source_unavailable`. Pass `sections[].source_ref` with the matching `source` to open the exact link context returned with a section, and reuse `search.source_ref` and `pagination.next_page` for later pages. Wayfarer encrypts the reference; it expires after ten minutes or a server restart and does not replace API authentication. A `410 recommendation_source_ref_unavailable` response means the frontend should reload recommendations. The reference pins the query inputs, not the live results or ranking.

Example: `GET /v1/jobs?q=DevOps&geo_id=90009870&workplace=remote,hybrid&posted_within=week`.

| Filter | Accepted values |
| --- | --- |
| `geo_id` or `geo_ids` | Numeric LinkedIn geography ID or up to 20 comma-separated IDs from `/v1/jobs/locations`. Use only one of these parameters. |
| `company_id` or `company_ids` | Numeric LinkedIn organization ID or up to 20 comma-separated IDs from `/v1/jobs/companies`, not company slugs. Use only one of these parameters. |
| `posted_within` | `day`, `week`, `month` |
| `workplace` | `remote`, `hybrid`, `onsite` |
| `experience` | `entry`, `senior`, `manager`, `director`, `executive` |
| `employment_type` | `full_time`, `part_time`, `contract`, `internship`, `volunteer` |
| `suggested_facet_ids` | Up to 12 comma-separated IDs from `search.suggested_facets`. Reuse them with the search that returned them. |
| `easy_apply`, `in_network`, `verified`, `under_10_applicants` | `true` to enable the corresponding LinkedIn filter; `false` leaves it off. |

Company autocomplete preserves LinkedIn's suggestion order. An explicit empty picker response returns `{"items":[],"status":"no_suggestions_observed"}`; an unrecognized response is an upstream error, not an empty result.

All filters require `q`. Workplace, experience, and employment type accept comma-separated values. Pass `pagination.next_page` back with the same `q` and filters. The API accepts pages 1–100 and returns up to 25 cards per page; the order may change between calls. An explicitly empty page whose offset meets or exceeds LinkedIn's positive, unqualified result total returns `200` with `pagination.out_of_range: true`. An empty page with no count, a zero count, or an approximate count does not establish this condition.

Job search returns published job postings and public search metadata; viewer-specific alert state is omitted.

People, company, and vertical search (`posts`, `schools`, `groups`, `events`, `all`) use LinkedIn's search-result pages. The adapter validates the final keyword and current page against the request, and only emits an empty result when LinkedIn displays its explicit localized no-results heading. A loading skeleton or unrecognized layout is an upstream contract error, not an empty page. Search pagination reflects visible navigation controls and does not assert completeness.

When available, `search.suggested_facets` lists LinkedIn's query-specific filters in toolbar order. Each entry includes `id`, a localized `label`, and `selected` as shown by LinkedIn. For example, if a DevOps search suggests AWS with ID `230001:277008`, use `GET /v1/jobs?q=DevOps&suggested_facet_ids=230001%3A277008`. Suggestions can change with the query, account, or selected filters; the field is omitted when none can be identified.

LinkedIn may show similar jobs when no exact matches are available. Wayfarer preserves those results and marks the response `search.match_mode: "broadened"` when LinkedIn explicitly says so. A response marked `results` does not certify that every card matches every filter. When shown, `search.result_count` is accompanied by a qualifier such as `exact` or `more_than`, and `search.result_count_label` preserves the displayed label. `search.notice` carries LinkedIn's explanation when displayed. If LinkedIn changes the requested keyword, page, or supported filters in the final URL, the API returns `502` with `upstream_search_changed` rather than silently serving a different search. See the [jobs parity checks](docs/jobs-parity.md).

Job cards may include `compensation_label` and `benefits_label` when LinkedIn displays recognizable text. These are localized display strings, not normalized salary data or a complete benefits list. Viewer-specific saved, viewed, and network labels are omitted.

Job detail includes `description` as plain text. When the description's structure is recognized, `description_blocks` also provides paragraphs, headings, and flat ordered or unordered lists in their original sequence. Render these as text, not HTML. Use `description` when the optional blocks are absent.

In detail responses, `application_activity.kind` distinguishes clicks on an external Apply button from applications. `application_activity.qualifier` preserves whether the number is exact or a lower bound. Publication labels are relative text, not fabricated timestamps. Viewer-specific application status, saved state, and alert settings are omitted. A listing that shows its description but no longer accepts applications can still return `200` with `application_status: "closed"`. An explicit invalid-or-deleted listing page returns `404 job_not_found`; a generic loading error does not. Detail also includes `compensation_label` when a recognizable salary chip is displayed.

### Personal, company, and school profiles

`GET /v1/profiles/{slug}` opens `/in/{slug}/` in a temporary background tab using `ReadRendered` (CDP focus emulation plus a `1280×900` viewport override) so LinkedIn hydrates scroll-triggered lazy SDUI sections without bringing Chrome to the foreground. The profile extractor scrolls `main#workspace` and ancestor scrollers in bounded steps, handles React hydration root replacement and scroll resets while core sections mount, and omits sections that are absent or not visible. `GET /v1/profiles/{slug}/details/{section}` reads the corresponding third-party profile details sub-route in a temporary rendered tab across all 17 supported sections. It returns visible row text and links, not a normalized record schema; results are always partial because the DOM does not expose a verified end-of-list signal. A zero-row result is marked `load_incomplete` and is not evidence of an empty list. `GET /v1/profiles/{slug}/contact-info` reads the `/in/{slug}/overlay/contact-info/` overlay.

`GET /v1/companies/{slug}` reads `/company/{slug}/about/` in a standard temporary tab, extracting the top card, Overview `<dl>` details, `ranking_label`, workplace policy, commitments and their public resources (up to 10 per commitment). Resource URLs must use HTTP(S) and omit credentials; literal private/loopback/link-local/unspecified/multicast IPs and `localhost`, `.local`, or `.internal` hosts are filtered. DNS is not resolved, so hostnames are not checked against their final destinations; Wayfarer does not request these resource URLs. Company locations use embedded `bpr-guid-*` payload fallbacks for `groupedLocations` and normalized `followerCount` states; sidebar affiliated/similar pages are also extracted. `GET /v1/companies/{slug}/people` reads the company's `/people/` tab (insights and visible member cards), and `GET /v1/schools/{slug}` reads `/school/{slug}/about/`.

Standard tab reads use a `25s` timeout; rendered reads (`GET /v1/profiles/{slug}`, `GET /v1/jobs?limit=…`, and `profile_match` source resolution) use a `90s` CDP timeout (with up to `75s` of extractor hydration polling on profiles), and the HTTP server uses a `95s` write timeout so rendered reads and tab cleanup can finish. Explicit unavailable profile, company, post, or school pages return `404` (`profile_not_found`, `company_not_found`, `post_not_found`, or `school_not_found`).

With `WAYFARER_CHROME_WS` pointing to an authenticated Chrome session, opt-in live verification for profiles and companies runs via:

```bash
WAYFARER_LIVE_PROFILES=1 go test ./internal/api ./internal/linkedin -run '^TestLiveProfilesAndCompanies' -count=1
```

Responses are JSON and are not cached. Errors use `{"error":{"code":"…","message":"…"}}`. An unreachable or unapproved Chrome debugger returns `503 upstream_debugger_unavailable`; an expired or challenged LinkedIn session returns `503 upstream_auth_required` when detected (or `401 session_invalid` when a `wf_tok_...` session token fails automatic revalidation). An expected page that does not render in time returns `504`. The proxy performs no write actions on LinkedIn and does not click Apply, Save, Like, Connect, Follow, Send, or Post. Normal page views may still be recorded by LinkedIn.

## Scope

This is not a complete LinkedIn API, and all LinkedIn surfaces are read-only. Wayfarer covers authentication/viewer session inspection, personalized feed and post/comment reading, job recommendations/search/detail/tracker, public people/company and vertical searches (`posts`, `schools`, `groups`, `events`, `all`), personal profiles (inline sections, all 17 `/details/{section}` sub-routes, contact info, and timeline posts), company profiles (About, jobs, people, and timeline posts), school profiles, and read-only social surfaces (notifications, 1st-degree connections, pending invitations, and messaging conversation summaries).

Feed reads, expanded job recommendations, and social list endpoints are bounded scans rather than stateful cross-request cursors. Extraction targets the observed Spanish and English LinkedIn interface. The `/v1` contract is independent of LinkedIn's markup, though upstream layout changes may require adapter updates. The API uses a temporary background tab per request and attempts to close it even on cancellation. It does not reuse or navigate the user's open tabs. Losing the debugger connection or interrupting the process may leave a temporary tab behind.

- `cmd/wayfarer/`: server setup
- `internal/api/`: versioned routes, auth token store, request validation middleware, and response handling
- `internal/chrome/`: minimal CDP transport, interactive login navigation, and temporary-tab lifecycle
- `internal/linkedin/`: LinkedIn page adapters, typed response models, and embedded browser scripts (`internal/linkedin/scripts/*.js`)
- [`docs/openapi.json`](docs/openapi.json): OpenAPI 3.1.0 specification covering all 34 endpoints
- [`docs/linkedin-endpoint-inventory.md`](docs/linkedin-endpoint-inventory.md): inventory of observed LinkedIn surfaces and Wayfarer coverage
- [`docs/upstream.md`](docs/upstream.md): observed upstream data sources and remaining research

Run unit tests with `go test ./...` when Go is available. Run all dependency-free extractor fixture suites with `node --test tests/*.test.cjs`.
