# notes-api

A notes REST API built with Gin, GORM and PostgreSQL, using a handler → service → repository layout.

This is **v7**: JWT auth, note ownership, admin routes and refresh tokens (v4), security hardening (v5) and tests (v6), plus structured logging with zap, request IDs, health and readiness probes, and graceful shutdown.

## Requirements

- Go 1.27.4 or newer (`go.mod` pins `toolchain go1.27.4`, so an older Go downloads it automatically)
- Docker (for PostgreSQL)

## Setup

1. Start PostgreSQL:

   ```bash
   docker run --name notes-db \
     -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=notes \
     -p 5432:5432 -d postgres:16
   ```

2. Clone and configure:

   ```bash
   git clone git@github.com:namansahu2606/notes-api.git
   cd notes-api
   cp .env.example .env    # then set a real JWT_SECRET
   ```

3. Run:

   ```bash
   go run ./cmd/api
   ```

   It logs `connected to database`, `migrated tables` and `listening`, then serves on port 8080. Press Ctrl+C to stop it gracefully (see [Graceful shutdown](#graceful-shutdown)).

   Upgrading a v3 database: v4 adds a required `notes.user_id` column, so notes created before v4 (which have no owner) must be deleted first, e.g. `docker exec notes-db psql -U postgres -d notes -c 'DELETE FROM notes'`.

## Settings

Read from environment variables, or from `.env` in development (`.env` is never committed).

| Variable | Required | Default |
|---|---|---|
| `APP_ENV` | no | `development` (human-readable logs); `production` gives JSON logs |
| `PORT` | no | `8080` |
| `DATABASE_URL` | yes | |
| `JWT_SECRET` | yes, at least 32 characters | |
| `LOG_LEVEL` | no | `info`; one of `debug`, `info`, `warn`, `error` (`debug` also logs every SQL query and turns on Gin debug mode) |
| `CORS_ALLOWED_ORIGINS` | no | none; comma-separated origins such as `http://localhost:3000,https://notes.example.com` |
| `TRUSTED_PROXIES` | no | none; comma-separated IPs or CIDR ranges of your reverse proxies |

A missing or invalid setting stops startup with a clear message, e.g. `DATABASE_URL is required` or `CORS_ALLOWED_ORIGINS: "*" is not allowed because credentials are allowed; list each origin`.

## Endpoints

| Method | Path | Does | Success | Errors |
|---|---|---|---|---|
| POST | `/api/v1/auth/register` | Create an account | 201 + the user | 400, 409 |
| POST | `/api/v1/auth/login` | Log in | 200 + access and refresh tokens | 400, 401 |
| POST | `/api/v1/auth/refresh` | Swap a refresh token for new tokens | 200 + access and refresh tokens | 400, 401 |
| POST | `/api/v1/auth/logout` | Revoke a refresh token | 204, no body | 400 |
| GET | `/api/v1/auth/me` 🔒 | The logged-in user | 200 + the user | 401 |
| POST | `/api/v1/notes` 🔒 | Create a note owned by you | 201 + the note | 400, 401 |
| GET | `/healthz` | Liveness: the process is up (also answers `HEAD`) | 200 `{"status":"ok"}` | |
| GET | `/readyz` | Readiness: pings PostgreSQL (2 s timeout) | 200 `{"status":"ok","checks":{"database":"ok"}}` | 503 `{"status":"unavailable","checks":{"database":"unreachable"}}` |
| GET | `/api/v1/notes` 🔒 | List **your** notes; `?search=` filters by title, `?sort=` orders them | 200 + list | 400, 401 |
| GET | `/api/v1/notes/:id` 🔒 | Get one of your notes | 200 + the note | 400, 401, 403, 404 |
| PUT | `/api/v1/notes/:id` 🔒 | Update title, body and priority of your note | 200 + the note | 400, 401, 403, 404 |
| DELETE | `/api/v1/notes/:id` 🔒 | Delete your note (admins: any note) | 204, no body | 400, 401, 403, 404 |
| GET | `/api/v1/admin/users` 🔒 admin | List all users | 200 + list | 401, 403 |

🔒 needs the header `Authorization: Bearer <token>`.

A note:

```json
{
  "id": 1,
  "user_id": 1,
  "title": "Learning Go",
  "body": "Slices, maps and interfaces",
  "pinned": true,
  "priority": "high",
  "created_at": "2026-11-30T21:30:00Z",
  "updated_at": "2026-11-30T21:30:00Z"
}
```

| Field | Rules |
|---|---|
| `title` | required, 2–200 characters, not only spaces |
| `body` | optional, at most 10000 characters |
| `priority` | optional, `low`, `medium` or `high`; defaults to `medium` on create, unchanged on update if left out |
| `pinned` | optional on create |

## Authentication

**Register** with an email and a password of at least 8 characters:

```json
{"email": "naman@example.com", "password": "correct-horse"}
```

The password is hashed with bcrypt (cost 12) before it is stored; the response and the logs never contain it or its hash. Emails are stored in lower case, and a unique index on `users.email` rejects duplicates with `409 EMAIL_TAKEN`, even when two requests arrive at the same time.

**Log in** with the same body to get tokens:

```json
{"token": "eyJhbGciOiJIUzI1NiIs...", "token_type": "Bearer", "expires_in": 900, "refresh_token": "q3J0..."}
```

`token` is an HS256 JWT signed with `JWT_SECRET`. Its claims are `sub` (user id), `role` (`user` by default), `iat` and `exp` (15 minutes later). A wrong password or unknown email both return `401 INVALID_CREDENTIALS`, so the API does not reveal which emails exist.

**Call protected routes** with the header exactly as `Authorization: Bearer <token>` (one space, no quotes). `AuthRequired` parses the token with `jwt.WithValidMethods([]string{"HS256"})`, so `alg: none` or any other algorithm is rejected, and it requires `exp`. It then puts `user_id` and `role` in the Gin context for the handlers. A missing or malformed header, a bad signature or an expired token all return `401 UNAUTHORIZED`; the message says which (`Token is expired` means call `/auth/refresh` or log in again).

**Refresh** with `{"refresh_token": "..."}` before or after the access token expires. Refresh tokens are 32 random bytes, valid for 7 days, and only their SHA-256 hash is stored (`refresh_tokens.token_hash`). Each refresh deletes the old one in the same statement that reads it (`DELETE ... RETURNING`) and returns a new pair, so a refresh token works exactly once. **Log out** with the same body to delete it; it returns 204 even if the token was already gone.

### Ownership

Each note has a `user_id`, set from the token on create (never from the request body). `NoteService` enforces ownership: lists only contain your notes, and getting, updating or deleting someone else's note returns `403 FORBIDDEN`. Deleting a user deletes their notes and refresh tokens (`ON DELETE CASCADE`).

### Admins

`RequireRole("admin")` guards the `/api/v1/admin` group. Admins can list users and delete any note. There is no endpoint that grants the admin role; promote a user in the database, then log in again (or refresh) so the new role is in the token:

```bash
docker exec notes-db psql -U postgres -d notes -c "UPDATE users SET role='admin' WHERE email='naman@example.com'"
```

## Notes

- `?search=` matches titles case-insensitively (`title ILIKE ?`) using a parameterised query, so input like `' OR '1'='1` is treated as text, not SQL. `%` and `_` in the search are escaped, so they match literally instead of acting as wildcards.
- `?sort=` takes one of `-created_at` (default, newest first), `created_at`, `-updated_at`, `updated_at`, `title`, `-title`. Anything else returns `400 VALIDATION_FAILED`; the value is never put into SQL, it only picks one of these fixed `ORDER BY` columns.

## Security

**SQL injection.** Every query goes through GORM with `?` placeholders; none is built with `fmt.Sprintf` or string concatenation, and the only user-controlled ordering (`?sort=`) goes through an allow-list. `TestListSearchCannotEscapeOwnerScope` in `internal/repository` runs payloads like `' OR '1'='1`, `'; DROP TABLE notes;--` and `%' OR user_id <> 0 --` against PostgreSQL and checks that only the caller's own matching notes come back.

**CORS.** Browser requests are allowed only from the origins in `CORS_ALLOWED_ORIGINS` (exact scheme, host and port), with credentials allowed and the `Authorization` and `Content-Type` headers. A preflight from any other origin gets `403` with no `Access-Control-*` headers, so the browser blocks the call. `*` is rejected at startup because it cannot be combined with credentials. With no origins set, the CORS middleware is off and browsers on other origins cannot call the API. `curl` ignores CORS, so a request that works in curl can still fail in the browser; then check the exact origin is in the list.

**Rate limits** (per client IP, sliding one-minute window):

| Scope | Limit |
|---|---|
| every request | 100 per minute |
| `POST /api/v1/auth/login` | 5 per minute |

Going over returns `429 RATE_LIMITED` with a `Retry-After` header in seconds. The counters are kept in memory, so they reset on restart and are per instance.

The client IP comes from Gin's `ClientIP()`. By default no proxy is trusted, so `X-Forwarded-For` is ignored and a client cannot dodge the limit by faking it. Behind a reverse proxy or load balancer, put its address in `TRUSTED_PROXIES`; otherwise every request appears to come from the proxy and everyone shares one limit.

**Security headers** on every response, including errors and 404s:

| Header | Value |
|---|---|
| `X-Content-Type-Options` | `nosniff` |
| `X-Frame-Options` | `DENY` |
| `Content-Security-Policy` | `default-src 'none'; frame-ancestors 'none'` |
| `Referrer-Policy` | `no-referrer` |
| `Strict-Transport-Security` | `max-age=31536000; includeSubDomains` (browsers only honour it over HTTPS) |
| `Cross-Origin-Opener-Policy` | `same-origin` |
| `Permissions-Policy` | `camera=(), microphone=(), geolocation=()` |
| `Cache-Control` | `no-store`, so tokens and notes are not cached |

```bash
curl -I localhost:8080/healthz
```

**govulncheck.** `govulncheck ./...` (v1.10.0, database of 2026-11-24) first reported one finding, [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859): an HTTP/1 server crash in the standard library's `net/http`, present in Go 1.27.3 and fixed in 1.27.4. The API reaches it through `gin.Engine.Run`. It was fixed by adding `toolchain go1.27.4` to `go.mod`; the scan is now clean (`No vulnerabilities found.`).

## Logging

All logs go through [zap](https://github.com/uber-go/zap); nothing uses `log.Print` or `fmt.Print`. `APP_ENV=production` writes one JSON object per line (for log search tools), `development` writes readable console lines. `LOG_LEVEL` sets the minimum level.

**Request IDs.** `RequestID` runs first: it keeps an incoming `X-Request-ID` if it is 1–64 characters of `A-Z a-z 0-9 . _ -`, otherwise it generates a random 32-character hex id, and it always returns the id in the `X-Request-ID` response header. `RequestLogger` runs right after it, so every line carries the id.

**One line per request** with `request_id`, `method`, `path`, `status`, `latency`, `client_ip`, `bytes` and, when a valid token was sent, `user_id`. 5xx is logged at `error`, 4xx at `warn`, the rest at `info`; `/healthz` and `/readyz` log at `debug` so frequent probes do not flood the logs. The query string, headers and bodies are never logged, so tokens, passwords and search terms stay out of the logs.

```json
{"level":"info","ts":"2026-12-03T12:09:46.193+0530","caller":"handler/observability.go:74","msg":"request","env":"production","request_id":"7a6db41546424ee56c5d98acfb69b9ec","method":"GET","path":"/api/v1/notes","status":200,"latency":0.0018,"client_ip":"127.0.0.1","bytes":2,"user_id":25}
```

Unexpected errors (500s), recovered panics (with a stack trace) and failed readiness checks are logged with the same `request_id`, so `grep <id>` finds every line of a failing request. GORM logs through zap too: query errors and queries slower than 200 ms at `warn`, every query at `debug`, always with `$1` placeholders instead of values, so emails and password hashes never reach the logs.

## Health checks

- `/healthz` (liveness) only says the process can answer HTTP. It never touches the database, so a database outage does not make the platform restart a healthy API.
- `/readyz` (readiness) pings PostgreSQL and returns `503` when it cannot reach it, so a load balancer stops sending traffic until the database is back; it returns `200` again on its own once the database is reachable.

Both answer `GET` and `HEAD`, skip CORS and rate limiting (a platform may poll them every few seconds from one IP), and still get the security headers and a request ID.

```bash
curl -i localhost:8080/readyz                                    # 200
docker stop notes-db && curl -i localhost:8080/readyz            # 503; /healthz stays 200
docker start notes-db && curl -i localhost:8080/readyz           # 200 again
```

## Graceful shutdown

The server is an explicit `http.Server` (not `r.Run()`). `signal.NotifyContext` waits for Ctrl+C (`SIGINT`) or `SIGTERM`; then it logs `shutting down`, stops accepting new connections and calls `srv.Shutdown` with a 10-second timeout so requests already running can finish. It logs `shutdown complete` once they have. If a request is still running after 10 seconds, it logs `graceful shutdown failed, closing connections` and closes them.

This was checked with a temporary `/debug/slow` endpoint (removed before committing) that sleeps for 5 seconds:

```
12:20:03.883  INFO  slow request started   {"request_id": "cdfec765..."}
12:20:04.895  INFO  shutting down          {"timeout": "10s"}          <- Ctrl+C one second in
12:20:08.884  INFO  request                {"request_id": "cdfec765...", "path": "/debug/slow", "status": 200, "latency": "5.000992439s"}
12:20:09.116  INFO  shutdown complete
```

A new request sent during shutdown was refused, the slow request still got its `200`, and with a 20-second request the server gave up after exactly 10 seconds.

## Errors

Every error response has the same shape:

```json
{
  "code": "VALIDATION_FAILED",
  "message": "Request body is invalid",
  "details": {
    "title": "must be at least 2 characters",
    "priority": "must be one of: low medium high"
  }
}
```

| Status | `code` | When |
|---|---|---|
| 400 | `VALIDATION_FAILED` | a field breaks a rule, or the id is not a positive integer; `details` maps each field to its message |
| 400 | `INVALID_JSON` | the body is not valid JSON |
| 401 | `INVALID_CREDENTIALS` | wrong email or password on login |
| 401 | `UNAUTHORIZED` | missing, malformed, expired or wrongly signed access token, or an unknown, used or expired refresh token |
| 403 | `FORBIDDEN` | the note belongs to another user, or the route needs the admin role |
| 404 | `NOT_FOUND` | no note with that id |
| 429 | `RATE_LIMITED` | over the rate limit; wait for `Retry-After` seconds |
| 409 | `EMAIL_TAKEN` | registering an email that already has an account |
| 500 | `INTERNAL` | anything unexpected, including a panic; the details are logged on the server, never sent to the client |

`details` is left out when there is nothing field-specific to report.

## Try it with curl

```bash
B=localhost:8080/api/v1
curl -i -X POST $B/auth/register -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"correct-horse"}'                    # 201
curl -i -X POST $B/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"wrong-horse"}'                      # 401 INVALID_CREDENTIALS

LOGIN=$(curl -s -X POST $B/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"correct-horse"}')
TOKEN=$(echo "$LOGIN" | jq -r .token)
REFRESH=$(echo "$LOGIN" | jq -r .refresh_token)
AUTH="Authorization: Bearer $TOKEN"

curl -i $B/notes                                                                   # 401, no token
curl -i $B/auth/me -H "$AUTH"                                                      # 200
curl -i -X POST $B/notes -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"title":"Learning Go","body":"Slices, maps and interfaces","pinned":true,"priority":"high"}'  # 201
curl -i $B/notes -H "$AUTH"                                                        # 200, only your notes
curl -i "$B/notes?search=go" -H "$AUTH"                                            # 200
curl -i "$B/notes?sort=title" -H "$AUTH"                                           # 200, A to Z
curl -i "$B/notes?sort=title;DROP%20TABLE%20notes" -H "$AUTH"                      # 400, not in the allow-list
curl -i -G $B/notes --data-urlencode "search=' OR '1'='1" -H "$AUTH"              # 200, only your matching notes
curl -i -X PUT $B/notes/1 -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"title":"Learning Go, part 2","body":"Goroutines and channels"}'            # 200 (403 if not yours)
curl -i $B/admin/users -H "$AUTH"                                                  # 403 unless admin
curl -i -X DELETE $B/notes/1 -H "$AUTH"                                            # 204

curl -i -X POST $B/auth/refresh -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}"                                           # 200, new pair
curl -i -X POST $B/auth/refresh -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}"                                           # 401, already used
curl -i -X POST $B/auth/logout -H 'Content-Type: application/json' \
  -d '{"refresh_token":"<the new refresh_token>"}'                                 # 204

curl -I localhost:8080/healthz                                                    # 200 + security headers and X-Request-ID
curl -i -X OPTIONS $B/notes -H 'Origin: http://localhost:3000' \
  -H 'Access-Control-Request-Method: GET'                                          # 204 + Access-Control-* headers
curl -i -X OPTIONS $B/notes -H 'Origin: https://evil.example' \
  -H 'Access-Control-Request-Method: GET'                                          # 403, no CORS headers
for i in 1 2 3 4 5 6; do curl -s -o /dev/null -w "%{http_code}\n" -X POST $B/auth/login \
  -H 'Content-Type: application/json' -d '{"email":"naman@example.com","password":"wrong"}'; done
                                                                                   # 401 x5, then 429
```

## Try it with Postman

Import `postman/notes-api.postman_collection.json`, then run the collection top to bottom (Collection → Run). Each request has tests that check its status code. The collection sends `Authorization: Bearer {{token}}` on every request; **Log in** fills `token` and `refreshToken`, and **Create a note** stores the new id in `noteId`. A second user (B) checks that A's note is hidden and returns 403, and the last requests refresh, reuse the old refresh token (401), log out and refresh again (401). The collection logs in 3 times, so running it twice within a minute hits the 5-per-minute login limit (429); wait a minute between runs. Change the `rootUrl` and `baseUrl` collection variables if the API is not on `localhost:8080`.

## Layout

```
notes-api/
├── cmd/api/main.go          config, logger, database, router, http.Server with graceful shutdown
├── internal/
│   ├── config/              Config struct and Load(): .env, defaults and validation
│   ├── logger/              builds the zap logger from APP_ENV and LOG_LEVEL
│   ├── database/            connects to PostgreSQL with GORM, logging through zap
│   ├── model/               Note, User and RefreshToken
│   ├── repository/          note, user and refresh-token repositories (every query uses WithContext)
│   ├── service/             NoteService (ownership), AuthService (bcrypt, JWT, refresh), UserService
│   └── handler/             NewRouter (all routes), DTOs, handlers, RequestID, RequestLogger, probes, auth, CORS, rate limits, headers, errors
├── pkg/
│   ├── apperror/            AppError and error codes
│   └── response/            ErrorResponse and ValidationDetails
└── postman/                 Postman collection
```

## Tests

| Package | Kind | What it covers |
|---|---|---|
| `internal/service` | unit, in-memory fake repositories | create validation, ownership on get/update/delete, sort allow-list, register (duplicate email, weak password), login failures, refresh rotation/reuse/expiry, JWT parsing (expired, forged, `alg: none`, HS512) |
| `internal/handler` | `httptest` against the real router (`NewRouter`) with real services and fake repositories | every auth and notes endpoint with a success case and its 400/401/403/404/409 failures, plus rate limits (429), CORS, security headers, hidden 500s, panic recovery, request IDs, the request log line (fields and level, captured with zap's observer) and `/healthz`/`/readyz` with the database up and down |
| `internal/repository` | integration, real PostgreSQL | CRUD, owner scoping, every sort order, unique indexes, foreign keys and `ON DELETE CASCADE`, `DELETE ... RETURNING` for refresh tokens, SQL injection attempts |

Every test builds its own fakes; the integration tests create their own users and delete them with `t.Cleanup`. Tests use bcrypt's minimum cost so the service suite runs in well under a second; production still uses cost 12.

The integration tests use the `notes_test` database in the same container (create it once with `docker exec notes-db createdb -U postgres notes_test`), or `TEST_DATABASE_URL` if set. `go test -short ./...` skips them, so it needs no database.

## Check

```bash
go build ./...
go vet ./...
go test -short ./...                                   # unit and handler tests only, no database
go test ./...                                          # also the PostgreSQL integration tests
go test -race -coverprofile=cover.out ./...            # race detector and coverage
go tool cover -func=cover.out | tail -1                # total
go tool cover -html=cover.out                          # line-by-line report in the browser
go install golang.org/x/vuln/cmd/govulncheck@latest && govulncheck ./...
```

Current coverage is 70.8% in total: `internal/handler` 97.3%, `internal/service` 93.6%, `internal/repository` 88.5%. `cmd/api` (startup and graceful shutdown, checked by hand as shown above), `internal/config`, `internal/database`, `internal/logger` and the small `pkg/` packages have no tests of their own; the handler tests exercise `pkg/apperror` and `pkg/response` indirectly, but Go only counts coverage inside each package's own tests.
