# Wayfarer v2

> **Versions:** This document covers **v2** (stateless RESTful API gateway with zero external Go dependencies). For the **v1** local Chrome CDP proxy architecture, see [README.v1.md](README.v1.md) or checkout tag `v1`.

Wayfarer is a 100% stateless, RESTful HTTP/JSON API gateway for alternative frontends, written in pure Go standard library with zero external dependencies. It sits in front of one or more upstream execution workers and adds caching, request coalescing, rate limiting, session routing, and CORS enforcement.

## Key Capabilities

- **Pure Go stdlib**: Zero third-party Go module dependencies (`go.mod` requires only Go 1.24+).
- **Stateless gateway**: No database, browser, or CDP state inside Wayfarer; all data operations are delegated over HMAC-SHA256-signed requests to upstream execution workers.
- **Multi-worker pool with circuit breaker**: Supports `http://`, `https://`, and `unix://` upstream worker endpoints with least-busy load balancing, automatic failover, exponential cooldowns, and pinned session affinity.
- **LRU cache + singleflight + SWR + ETag/304**: Bounded in-memory LRU cache (`-cache-size`) with singleflight request coalescing, stale-while-revalidate background refreshes, `X-Cache` headers (`hit`, `miss`, `stale`, `bypass`), and conditional `If-None-Match` -> `304 Not Modified`.
- **Per-client rate limiting**: Token-bucket limiter keyed by client IP (`-rate-limit`), emitting `RateLimit-Limit`, `RateLimit-Remaining`, and `Retry-After` headers (`/healthz` is exempt).
- **Dual anonymous & authenticated mode**: Public read endpoints serve cached responses anonymously or bypass cache with a user session; protected endpoints require a bearer token or `wayfarer_session` `HttpOnly` cookie issued by `POST /v2/auth/sessions`.
- **HMAC-signed media proxy**: `GET /v2/media` verifies time-limited HMAC-SHA256 signatures before streaming media through an upstream execution worker.
- **CORS & security headers**: Loopback origins allowed by default (`http://localhost`, `http://127.0.0.1`, `http://[::1]`), or configurable via `-cors-origins`, paired with `X-Content-Type-Options`, `X-Frame-Options`, and `Referrer-Policy`.

## Configuration

| Flag | Environment Variable | Default | Description |
| --- | --- | --- | --- |
| `-listen` | `WAYFARER_LISTEN` | `127.0.0.1:8765` | HTTP listen address (`host:port`). Restricted to loopback IPs unless `-allow-non-loopback` is enabled. |
| `-allow-non-loopback` | `WAYFARER_ALLOW_NON_LOOPBACK` | `false` | Set to `true` or `1` to allow binding to non-loopback interfaces. |
| `-workers` | `WAYFARER_WORKERS` | *(required)* | Comma-separated list of upstream execution worker endpoints (`http://`, `https://`, or `unix://`). |
| *(none)* | `WAYFARER_WORKER_SECRET` | *(required)* | Shared secret (`>= 32` characters) used for HMAC-SHA256 request signing toward upstream execution workers. |
| `-cors-origins` | `WAYFARER_CORS_ORIGINS` | *(loopback origins)* | Comma-separated list of allowed CORS origins (supports `*`). |
| `-cache-size` | `WAYFARER_CACHE_SIZE` | `2048` | Maximum number of entries in the in-memory LRU cache. |
| `-rate-limit` | `WAYFARER_RATE_LIMIT` | `120` | Per-client-IP rate limit in requests per minute. |
| *(none)* | `WAYFARER_MEDIA_SECRET` | *(random per process)* | Optional HMAC-SHA256 secret for verifying signed `/v2/media` URLs. |

## Quickstart

Build and run the gateway:

```bash
export WAYFARER_WORKERS="http://127.0.0.1:9001"
export WAYFARER_WORKER_SECRET="replace-with-a-random-secret-of-at-least-32-chars"

go build ./cmd/wayfarer
./wayfarer
```

Check health and pool status:

```bash
curl -s http://127.0.0.1:8765/healthz
curl -s http://127.0.0.1:8765/v2/status
```

Run tests with the race detector:

```bash
go test -race ./...
```

## Response & Error Contracts

All `/v2/*` JSON responses (except `/v2/openapi.json` and `/v2/media`) use a uniform envelope:

```json
{
  "data": {},
  "meta": {
    "cache": "hit",
    "fetched_at": "2026-12-02T20:00:00Z",
    "duration_ms": 42
  }
}
```

Errors follow [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) (`application/problem+json`):

```json
{
  "type": "about:blank",
  "title": "Unauthorized",
  "status": 401,
  "code": "auth_required",
  "detail": "authentication is required",
  "retryable": false,
  "login_url": "/v2/auth/sessions"
}
```

## REST API (`/v2/*`)

The full machine-readable contract is embedded and served at `GET /v2/openapi.json` ([`docs/openapi.json`](docs/openapi.json)).

### System

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /healthz` | Public | No | Process liveness check (`{"status":"ok"}`); exempt from rate limiting. |
| `GET /v2/status` | Public | No | Upstream worker pool status and LRU cache metrics. |
| `GET /v2/openapi.json` | Public | No | Embedded OpenAPI 3.1.0 specification. |
| `GET /v2/media` | Signed (`url`, `exp`, `sig`) | `max-age=3600` | HMAC-verified media proxy relayed through an upstream worker. |

### Auth & Account

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `POST /v2/auth/sessions` | Public | No | Register session cookies (`li_at`, `jsessionid`) with a worker and issue a `wf_tok_...` bearer token + `wayfarer_session` cookie. |
| `GET /v2/auth/session` | Required | No | Inspect active token metadata and bound account. |
| `DELETE /v2/auth/session` | Required | No | Revoke the active session token, clear cookie, and close the upstream worker session. |
| `GET /v2/me` | Required | No | Authenticated viewer profile summary. |
| `GET /v2/me/settings` | Required | No | Authenticated viewer account settings. |

### Profiles

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /v2/profiles/{slug}` | Optional | 5m / 15m SWR | Member profile; supports `?include=contact,network,skills,posts` parallel composition. |
| `GET /v2/profiles/{slug}/sections/{section}` | Optional | 5m / 15m SWR | Specific profile details section. |
| `GET /v2/profiles/{slug}/contact` | Optional | 5m / 15m SWR | Profile contact info. |
| `GET /v2/profiles/{slug}/network` | Optional | 5m / 15m SWR | Profile network summary. |
| `GET /v2/profiles/{slug}/skills` | Optional | 10m / 30m SWR | Profile skills list. |
| `GET /v2/profiles/{slug}/posts` | Optional | 3m / 10m SWR | Recent posts from a member profile. |
| `POST /v2/profiles/{urn}/follow` | Required | No | Follow a member profile. |
| `DELETE /v2/profiles/{urn}/follow` | Required | No | Unfollow a member profile. |

### Companies & Schools

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /v2/companies/{slug}` | Optional | 10m / 30m SWR | Company profile overview. |
| `GET /v2/companies/{id}/jobs` | Optional | 5m / 15m SWR | Job listings for a company. |
| `GET /v2/companies/{id}/people` | Optional | 5m / 15m SWR | People associated with a company (`?q=`, `?page=`). |
| `GET /v2/companies/{slug}/posts` | Optional | 3m / 10m SWR | Recent posts from a company page (`?limit=`). |
| `POST /v2/companies/{id}/follow` | Required | No | Follow a company. |
| `DELETE /v2/companies/{id}/follow` | Required | No | Unfollow a company. |
| `GET /v2/schools/{slug}` | Optional | 10m / 30m SWR | School profile overview. |

### Jobs

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /v2/jobs` | Optional | 3m / 10m SWR | Job search (`q`, `page`, `geo_id`, `company_id`, `workplace`, `experience`, `employment_type`, `posted_within`, `easy_apply`). |
| `GET /v2/jobs/recommended` | Required | No | Personalized job recommendations. |
| `GET /v2/jobs/saved` | Required | No | Saved jobs list. |
| `GET /v2/jobs/applied` | Required | No | Applied jobs list. |
| `GET /v2/jobs/tracker` | Required | No | Tracked jobs by `?stage=saved\|applied\|interview\|archived`. |
| `GET /v2/jobs/preferences` | Required | No | Authenticated viewer job preferences. |
| `GET /v2/jobs/locations` | Optional | 10m / 30m SWR | Location autocomplete (`?q=`). |
| `GET /v2/jobs/companies` | Optional | 10m / 30m SWR | Company autocomplete (`?q=`). |
| `GET /v2/jobs/{id}` | Optional | 5m / 15m SWR | Job posting detail. |
| `POST /v2/jobs/{id}/saved` | Required | No | Bookmark/save a job posting. |
| `DELETE /v2/jobs/{id}/saved` | Required | No | Remove a job posting from saved jobs. |

### Feed & Posts

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /v2/feed` | Required | No | Personalized feed (`?limit=`, `?sort=`). |
| `POST /v2/posts` | Required | No | Create a new post. |
| `GET /v2/posts/{id}` | Optional | 3m / 10m SWR | Single post detail. |
| `DELETE /v2/posts/{id}` | Required | No | Delete an authored post. |
| `GET /v2/posts/{id}/comments` | Optional | 2m / 5m SWR | List comments on a post. |
| `POST /v2/posts/{id}/comments` | Required | No | Create a comment on a post. |
| `GET /v2/posts/{id}/reactions` | Optional | 2m / 5m SWR | List reactions on a post. |
| `POST /v2/posts/{id}/reactions` | Required | No | Add or update a reaction on a post. |
| `DELETE /v2/posts/{id}/reactions` | Required | No | Remove a reaction from a post. |

### Search

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /v2/search/{vertical}` | Optional | 3m / 10m SWR | Search across `people`, `companies`, `posts`, `schools`, `groups`, `events`, or `all`. |

### Notifications, Network & Messaging

| Method & Path | Auth | Cache | Description |
| --- | --- | --- | --- |
| `GET /v2/notifications` | Required | No | List notifications. |
| `GET /v2/notifications/badge` | Required | No | Unread notification badge count. |
| `POST /v2/notifications/{urn}/read` | Required | No | Mark a notification as read. |
| `GET /v2/network/connections` | Required | No | List 1st-degree connections. |
| `DELETE /v2/network/connections/{urn}` | Required | No | Remove a connection. |
| `GET /v2/network/invitations` | Required | No | List pending invitations (`?direction=received\|sent`). |
| `POST /v2/network/invitations` | Required | No | Send a connection invitation. |
| `POST /v2/network/invitations/{id}/respond` | Required | No | Accept or ignore an invitation. |
| `GET /v2/messaging/conversations` | Required | No | List messaging conversations. |
| `GET /v2/messaging/conversations/{urn}/messages` | Required | No | List messages in a conversation. |
| `POST /v2/messaging/conversations/{urn}/messages` | Required | No | Send a message in a conversation. |
| `GET /v2/messaging/counts` | Required | No | Unread messaging counts. |
| `POST /v2/messaging/seen` | Required | No | Mark conversations as seen. |
