# notes-api

A notes REST API built with Gin, GORM and PostgreSQL, using a handler → service → repository layout.

This is **v3**: users can register and log in to get a JWT. Notes are not tied to users yet, so anyone can still read and change every note; note owners come in v4.

## Requirements

- Go 1.27 or newer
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

   It logs `connected to database` and `migrated users and notes tables`, then listens on port 8080.

## Settings

Read from environment variables, or from `.env` in development (`.env` is never committed).

| Variable | Required | Default |
|---|---|---|
| `PORT` | no | `8080` |
| `DATABASE_URL` | yes | |
| `JWT_SECRET` | yes, at least 32 characters | |
| `LOG_LEVEL` | no | `info` (`debug` turns on Gin debug mode) |

A missing or invalid setting stops startup with a clear message, e.g. `DATABASE_URL is required`.

## Endpoints

| Method | Path | Does | Success | Errors |
|---|---|---|---|---|
| POST | `/api/v1/auth/register` | Create an account | 201 + the user | 400, 409 |
| POST | `/api/v1/auth/login` | Log in | 200 + a JWT | 400, 401 |
| POST | `/api/v1/notes` | Create a note | 201 + the note | 400 |
| GET | `/api/v1/notes` | List notes, newest first; `?search=` filters by title | 200 + list | |
| GET | `/api/v1/notes/:id` | Get one note | 200 + the note | 400, 404 |
| PUT | `/api/v1/notes/:id` | Update title, body and priority | 200 + the note | 400, 404 |
| DELETE | `/api/v1/notes/:id` | Delete a note | 204, no body | 400, 404 |

A note:

```json
{
  "id": 1,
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

**Log in** with the same body to get a token:

```json
{"token": "eyJhbGciOiJIUzI1NiIs...", "token_type": "Bearer", "expires_in": 900}
```

The token is an HS256 JWT signed with `JWT_SECRET`. Its claims are `sub` (user id), `role` (`user` by default), `iat` and `exp` (15 minutes later). A wrong password or unknown email both return `401 INVALID_CREDENTIALS`, so the API does not reveal which emails exist.

## Notes

- `?search=` matches titles case-insensitively (`title ILIKE '%go%'`) using a parameterised query, so input like `'; DROP TABLE notes;--` is treated as text, not SQL.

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
| 404 | `NOT_FOUND` | no note with that id |
| 409 | `EMAIL_TAKEN` | registering an email that already has an account |
| 500 | `INTERNAL` | anything unexpected, including a panic; the details are logged on the server, never sent to the client |

`details` is left out when there is nothing field-specific to report.

## Try it with curl

```bash
curl -i -X POST localhost:8080/api/v1/auth/register -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"correct-horse"}'                    # 201
curl -i -X POST localhost:8080/api/v1/auth/register -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"correct-horse"}'                    # 409 EMAIL_TAKEN
curl -i -X POST localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"correct-horse"}'                    # 200 + token
curl -i -X POST localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"naman@example.com","password":"wrong-horse"}'                      # 401 INVALID_CREDENTIALS

curl -i -X POST localhost:8080/api/v1/notes -H 'Content-Type: application/json' \
  -d '{"title":"Learning Go","body":"Slices, maps and interfaces","pinned":true,"priority":"high"}'  # 201
curl -i -X POST localhost:8080/api/v1/notes -H 'Content-Type: application/json' \
  -d '{"title":"Shopping list","body":"Milk, bread"}'                               # 201
curl -i localhost:8080/api/v1/notes                                                # 200, newest first
curl -i 'localhost:8080/api/v1/notes?search=go'                                    # 200, only "Learning Go"
curl -i "localhost:8080/api/v1/notes?search=%27%3B%20DROP%20TABLE%20notes%3B--"    # 200, []
curl -i localhost:8080/api/v1/notes/1                                              # 200
curl -i -X PUT localhost:8080/api/v1/notes/1 -H 'Content-Type: application/json' \
  -d '{"title":"Learning Go, part 2","body":"Goroutines and channels"}'            # 200
curl -i -X POST localhost:8080/api/v1/notes -H 'Content-Type: application/json' \
  -d '{"title":"x","priority":"urgent"}'                                           # 400 VALIDATION_FAILED
curl -i localhost:8080/api/v1/notes/abc                                            # 400
curl -i -X DELETE localhost:8080/api/v1/notes/1                                    # 204
curl -i localhost:8080/api/v1/notes/1                                              # 404 NOT_FOUND
```

## Try it with Postman

Import `postman/notes-api.postman_collection.json`, then run the collection top to bottom (Collection → Run). Each request has tests that check its status code; **Create a note** stores the new id in the `noteId` variable for the later requests. Change the `baseUrl` collection variable if the API is not on `localhost:8080`.

## Layout

```
notes-api/
├── cmd/api/main.go          loads config, connects, migrates, wires the layers, starts Gin
├── internal/
│   ├── config/              Config struct and Load(): .env, defaults and validation
│   ├── database/            connects to PostgreSQL with GORM
│   ├── model/               Note and User
│   ├── repository/          GormNoteRepository and GormUserRepository (every query uses WithContext)
│   ├── service/             NoteService and AuthService (bcrypt, JWT) with their repository interfaces
│   └── handler/             request DTOs with binding tags, auth and note handlers, ErrorHandler and Recovery
├── pkg/
│   ├── apperror/            AppError and error codes
│   └── response/            ErrorResponse and ValidationDetails
└── postman/                 Postman collection
```

## Check

```bash
go build ./...
go vet ./...
go test ./internal/service/...
```
