# notes-api

A notes REST API built with Gin, GORM and PostgreSQL, using a handler → service → repository layout.

This is **v1**: anyone who can reach the API can read and change every note. Login and note owners come in later versions.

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
   cp .env.example .env
   ```

3. Run:

   ```bash
   go run ./cmd/api
   ```

   It logs `connected to database` and `migrated notes table`, then listens on port 8080.

## Settings

Read from environment variables, or from `.env` in development (`.env` is never committed).

| Variable | Required | Default |
|---|---|---|
| `PORT` | no | `8080` |
| `DATABASE_URL` | yes | |
| `LOG_LEVEL` | no | `info` (`debug` turns on Gin debug mode) |

A missing or invalid setting stops startup with a clear message, e.g. `DATABASE_URL is required`.

## Endpoints

| Method | Path | Does | Success | Errors |
|---|---|---|---|---|
| POST | `/api/v1/notes` | Create a note | 201 + the note | 400 |
| GET | `/api/v1/notes` | List notes, newest first; `?search=` filters by title | 200 + list | |
| GET | `/api/v1/notes/:id` | Get one note | 200 + the note | 400, 404 |
| PUT | `/api/v1/notes/:id` | Update title and body | 200 + the note | 400, 404 |
| DELETE | `/api/v1/notes/:id` | Delete a note | 204, no body | 400, 404 |

Invalid input returns **400**, an unknown id returns **404**, and anything unexpected returns **500**. Error bodies look like `{"error": "note not found"}`.

A note:

```json
{
  "id": 1,
  "title": "Learning Go",
  "body": "Slices, maps and interfaces",
  "pinned": true,
  "created_at": "2026-11-30T21:30:00Z",
  "updated_at": "2026-11-30T21:30:00Z"
}
```

- `title` is required, not blank, at most 200 characters.
- `body` and `pinned` are optional on create. `PUT` updates `title` and `body`.
- `?search=` matches titles case-insensitively (`title ILIKE '%go%'`) using a parameterised query, so input like `'; DROP TABLE notes;--` is treated as text, not SQL.

## Try it with curl

```bash
curl -i -X POST localhost:8080/api/v1/notes -H 'Content-Type: application/json' \
  -d '{"title":"Learning Go","body":"Slices, maps and interfaces","pinned":true}'   # 201
curl -i -X POST localhost:8080/api/v1/notes -H 'Content-Type: application/json' \
  -d '{"title":"Shopping list","body":"Milk, bread"}'                               # 201
curl -i localhost:8080/api/v1/notes                                                # 200, newest first
curl -i 'localhost:8080/api/v1/notes?search=go'                                    # 200, only "Learning Go"
curl -i "localhost:8080/api/v1/notes?search=%27%3B%20DROP%20TABLE%20notes%3B--"    # 200, []
curl -i localhost:8080/api/v1/notes/1                                              # 200
curl -i -X PUT localhost:8080/api/v1/notes/1 -H 'Content-Type: application/json' \
  -d '{"title":"Learning Go, part 2","body":"Goroutines and channels"}'            # 200
curl -i -X POST localhost:8080/api/v1/notes -H 'Content-Type: application/json' \
  -d '{"body":"no title"}'                                                         # 400
curl -i localhost:8080/api/v1/notes/abc                                            # 400
curl -i -X DELETE localhost:8080/api/v1/notes/1                                    # 204
curl -i localhost:8080/api/v1/notes/1                                              # 404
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
│   ├── model/               Note and ErrNotFound
│   ├── repository/          GormNoteRepository (every query uses WithContext)
│   ├── service/             NoteService, the NoteRepository interface and title rules
│   └── handler/             request DTOs, binding and error → status mapping
└── postman/                 Postman collection
```

## Check

```bash
go build ./...
go vet ./...
```
