# LinkedIn Reading Surfaces Inventory

## Scope and Evidence

This inventory maps the LinkedIn Web surfaces observed in an authenticated Chrome browsing session to Wayfarer's implemented, read-only HTTP API endpoints. All 34 endpoints are implemented, documented in [`README.md`](../README.md) and [`openapi.json`](openapi.json), and verified against the OpenAPI 3.1.0 contract.

Named upstream routes and operations are observations of the authenticated LinkedIn web application, not public interfaces or stable contracts. Operation identifiers with session suffixes, tokens, headers, cookies, observed entity IDs, and private bodies are intentionally omitted.

## Surfaces and Coverage

| Surface | Upstream LinkedIn Route / Observation | Wayfarer Coverage | Status | Notes |
| --- | --- | --- | --- | --- |
| Local health | Local process liveness check (no browser navigation). | `GET /healthz` | Implemented, synced with OpenAPI & README | Verifies HTTP listener availability only. |
| Authentication & session capture | `/login` and `/in/me/` session verification via Chrome CDP. | `GET /v1/auth/login`, `GET /v1/auth/callback`, `GET /v1/auth/status`, `POST /v1/auth/logout` | Implemented, synced with OpenAPI & README | Supports `redirect=true` (302 to LinkedIn login), HMAC-SHA256 `wf_tok_...` session tokens, live Chrome validation (`live=true`), and local token revocation. |
| Authenticated viewer identity | `GET /in/me/` rendered viewer session check. | `GET /v1/me` | Implemented, synced with OpenAPI & README | Returns `ViewerSession` (`authenticated`, `member_id`, `slug`, `name`, `headline`, `profile_url`, `premium`, `url`). |
| Personalized feed | `GET /feed/` rendered feed stream. | `GET /v1/feed` | Implemented, synced with OpenAPI & README | Supports `limit=1..30` and `sort=top\|recent`; emits `activity_id` when extracted. |
| Post detail & comments | `GET /feed/update/{urn}/` or `/posts/{slug}/` rendered post view and comment list. | `GET /v1/posts/{id}`, `GET /v1/posts/{id}/comments` | Implemented, synced with OpenAPI & README | Accepts numeric ID, URN, or post slug; returns `404 post_not_found` when unavailable. Comments support `limit=1..50`. |
| Profile & company post timelines | `GET /in/{slug}/recent-activity/all/` and `GET /company/{slug}/posts/`. | `GET /v1/profiles/{slug}/posts`, `GET /v1/companies/{slug}/posts` | Implemented, synced with OpenAPI & README | Bounded timeline reads (`limit=1..30`, default 10). |
| Public people search | `GET /search/results/people/` with `keywords`, `page`, `currentCompany`, and `geoUrn` (JSON arrays of numeric IDs). | `GET /v1/search/people` | Implemented, synced with OpenAPI & README | Extracts visible results and supports `current_company_id`, `geo_id`, or both, verifying that requested filters persist in the final URL. |
| Public company search | `GET /search/results/companies/` with `keywords` and `page`. | `GET /v1/search/companies` | Implemented, synced with OpenAPI & README | Extracts visible results, canonical slug/URL, page, and `has_next`. |
| Vertical searches (posts, schools, groups, events, all) | `GET /search/results/{content,schools,groups,events,all}/` with `keywords` and `page` (plus `sortBy` and `datePosted` for posts). | `GET /v1/search/posts`, `GET /v1/search/schools`, `GET /v1/search/groups`, `GET /v1/search/events`, `GET /v1/search/all` | Implemented, synced with OpenAPI & README | Strict JSON validation, explicit empty-heading checks, pagination flags (`has_next`, `has_previous`), and post filters (`sort`, `date_posted`). |
| Person detail, main profile | `GET /in/{slug}/` (also triggers `/flagship-web/rsc-action/actions/component` such as `profileCardsAboveActivity` and `profileCardsActivity`). | `GET /v1/profiles/{slug}` | Implemented, synced with OpenAPI & README | Uses rendered background tab scrolling to hydrate lazy SDUI sections; omits unavailable sections and marks truncated inline lists. |
| Person detail, expanded lists | `GET /in/{slug}/details/{section}/` sub-routes. | `GET /v1/profiles/{slug}/details/{section}` | Implemented, synced with OpenAPI & README | Covers all 17 allowed sections (`experience`, `education`, `skills`, `certifications`, `projects`, `recommendations`, `interests`, `languages`, `volunteering`, `volunteering-experiences`, `publications`, `honors`, `courses`, `organizations`, `patents`, `test-scores`, `causes`). Results remain `partial: true`, `completeness: "unknown"`. |
| Person contact info | `GET /in/{slug}/overlay/contact-info/` overlay. | `GET /v1/profiles/{slug}/contact-info` | Implemented, synced with OpenAPI & README | Extracts visible email, phone, IM, address, birthday, `connected_since`, websites, handles, and rendered sections. |
| Company detail, About | `GET /company/{slug}/about/` (and embedded `bpr-guid-*` payloads / sidebar cards). | `GET /v1/companies/{slug}` | Implemented, synced with OpenAPI & README | Adapts top card, `ranking_label`, overview, workplace policy, commitments (including filtered `commitments.resources`), locations, affiliated pages, and similar pages. |
| Jobs displayed on a company page | `GET /company/{slug}/jobs/` carousel. | `GET /v1/companies/{slug}/jobs` | Implemented, synced with OpenAPI & README | Pages 1–9; partial view that may include affiliated organizations. Cards without a verified posting ID omit `id` and `url`. |
| Company people & insights | `GET /company/{slug}/people/` (optional `keywords`). | `GET /v1/companies/{slug}/people` | Implemented, synced with OpenAPI & README | Extracts `associated_members_count`/`label`, demographic `insights`, and visible `people` cards. |
| Job recommendations & search | `GET /jobs/` recommendations and `GET /jobs/search-results/` with filters and pagination. | `GET /v1/jobs` | Implemented, synced with OpenAPI & README | Supports recommendations (`limit=1..50`), native **Show all** (`source` + encrypted `source_ref`), and keyword search (`q` + typed filters + `suggested_facet_ids`). Fails closed with `502 upstream_search_changed` if LinkedIn alters requested controls. |
| Job location & company typeahead | Job search location and company filter pickers. | `GET /v1/jobs/locations`, `GET /v1/jobs/companies` | Implemented, synced with OpenAPI & README | Returns geography IDs and organization IDs in LinkedIn picker order without selecting filters during lookup. |
| Job tracker | `GET /jobs-tracker/` pipeline tabs (`applied`, `saved`, `interview`, `archived`). | `GET /v1/jobs/tracker` | Implemented, synced with OpenAPI & README | Supports `stage` (default `saved`) and `page=1..20`. |
| Job detail | `GET /jobs/view/{id}/` posting view. | `GET /v1/jobs/{id}` | Implemented, synced with OpenAPI & README | Extracts description, `description_blocks`, metadata, `application_activity`, and `related_jobs` without clicking Apply or exposing viewer-specific alert/saved state. |
| Notifications | `GET /notifications/` rendered notification feed. | `GET /v1/notifications` | Implemented, synced with OpenAPI & README | Bounded read (`limit=1..50`, default 20) returning notification text, URL, relative time, and unread flag. |
| Network connections & invitations | `GET /mynetwork/invite-connect/connections/` and `GET /mynetwork/invitation-manager/{received,sent}/`. | `GET /v1/network/connections`, `GET /v1/network/invitations` | Implemented, synced with OpenAPI & README | Bounded read-only lists (`limit=1..50`); invitations support `direction=received\|sent`. |
| Messaging conversations | `GET /messaging/` rendered conversation list. | `GET /v1/messaging/conversations` | Implemented, synced with OpenAPI & README | Read-only conversation summaries (`limit=1..50`, default 20); does not open write actions or send messages. |
| School detail, About | `GET /school/{slug}/about/`. | `GET /v1/schools/{slug}` | Implemented, synced with OpenAPI & README | Extracts school overview, `alumni_count`, `followers_label`, description, and `logo_url`; returns `404 school_not_found` when unavailable. |

## Architecture & Safety Boundaries

- **Rendered DOM / CDP approach preserved:** Wayfarer continues to read rendered pages through temporary Chrome tabs over CDP rather than reimplementing internal Voyager or Flagship RPC payloads.
- **Read-only on LinkedIn:** No endpoint clicks Apply, Save, Like, Follow, Connect, Accept, or Send. `POST /v1/auth/logout` only revokes Wayfarer's local HMAC-signed API session token. Note that navigating to a LinkedIn page in Chrome may still be recorded as a normal page view by LinkedIn.
- **No completeness guarantees:** List and search endpoints return visible items within bounded scroll/page budgets and never fabricate exhaustiveness. Empty results are emitted only when LinkedIn renders an explicit empty-state signal.
- **Secret hygiene:** This document records normalized routes, operation categories, and contract behavior only. It contains no credentials, cookies, tokens, headers, response bodies, or observed personal/organizational IDs.

## Verification

- All 34 endpoints in [`openapi.json`](openapi.json) are documented in [`README.md`](../README.md) and verified by `TestOpenAPI*` in `internal/api/openapi_test.go`.
- Schema validation and error-code contract tests run via `go test -count=1 ./internal/api -run TestOpenAPI`.
