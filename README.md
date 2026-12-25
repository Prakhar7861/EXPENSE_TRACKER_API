# Expense Tracker API

An authenticated REST API built in Go with PostgreSQL, SQL migrations, bcrypt password hashing, HS256 JWT authentication, role-based authorization, per-IP rate limiting, and Docker Compose packaging.

## Tech Stack

- **Language:** Go (`net/http`, `pgx/v5`)
- **Database:** PostgreSQL 16 + `golang-migrate` SQL migrations
- **Auth & Security:** `bcrypt`, `golang-jwt/jwt/v5` (15-min expiry), `golang.org/x/time/rate`
- **Infra & Testing:** Docker Compose, Go `testing` + `httptest` (separate `expenses_test` DB), `curl`/`jq`, Bruno

## Project Structure

```text
cmd/api/main.go          # Entry point, routes, middleware chain, HTTP server
internal/config/         # Environment loading & URL-safe DSN builder
internal/auth/           # bcrypt hashing, timing-safe dummy check, JWT issue/parse
internal/middleware/     # Request ID, logging, panic recovery, rate limiter, auth, role check
internal/db/             # pgx pool, user & expense queries
internal/handlers/       # Auth, expenses, summary, and admin HTTP handlers
migrations/              # Numbered up/down SQL schema migrations
```

## Quick Start

1. Create `.env` from the template:
   ```bash
   cp .env.example .env
   ```
2. Set `POSTGRES_PASSWORD` and generate a `JWT_SECRET` in `.env`:
   ```bash
   openssl rand -base64 32
   ```
3. Build and start Postgres, migrations, and the API:
   ```bash
   docker compose up --build
   ```
4. Verify the server is running:
   ```bash
   curl -i http://localhost:8080/health
   ```

## API Endpoints

| Method | Path | Auth | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/health` | Public | API and database connectivity check |
| `POST` | `/auth/register` | Public | Register a new user (`role` defaults to `user`, returns `201`) |
| `POST` | `/auth/login` | Public | Authenticate and issue a 15-minute JWT (`200`) |
| `GET` | `/me` | Bearer JWT | Return the authenticated user's profile |
| `POST` | `/expenses` | Bearer JWT | Create an expense (`amount_paise` integer > 0, returns `201`) |
| `GET` | `/expenses` | Bearer JWT | List the authenticated user's expenses |
| `GET` | `/expenses/summary` | Bearer JWT | Totals and counts grouped by month (`YYYY-MM`) and category |
| `GET` | `/expenses/{id}` | Bearer JWT | Get one expense (`404` if missing or owned by another user) |
| `PUT` | `/expenses/{id}` | Bearer JWT | Update one expense (`404` if missing or owned by another user) |
| `DELETE` | `/expenses/{id}` | Bearer JWT | Delete one expense (`204`, or `404` if missing/not owned) |
| `GET` | `/admin/users` | Bearer JWT (`admin`) | List all users without password hashes (`403` for non-admins) |

### Promoting a User to Admin

```bash
docker compose exec db psql -U expense -d expenses -c \
  "UPDATE users SET role = 'admin' WHERE email = 'alice@example.com';"
```

Log in again afterward so the newly signed JWT carries `"role": "admin"`.

## Running Tests

Unit tests cover JWT parsing, expiry, signing-method validation, and role checks. Integration tests run against a dedicated `expenses_test` database (refusing to run unless the DB name ends in `_test`).

1. Ensure the `db` container is running and create the test database once:
   ```bash
   docker compose up -d db
   docker compose exec db psql -U expense -d expenses -c "CREATE DATABASE expenses_test;"
   ```
2. Run the full suite:
   ```bash
   go test -v ./...
   ```

## Security & Design Notes

- **Password hashing & anti-enumeration:** Passwords are stored as bcrypt hashes (never logged or returned). Failed logins run a dummy bcrypt check when an email does not exist and return the same `"invalid email or password"` error for both wrong email and wrong password.
- **JWT validation:** Tokens expire in 15 minutes and are parsed with `jwt.WithValidMethods([]string{"HS256"})`.
- **Ownership isolation:** Every expense query scopes rows using the `user_id` from the verified JWT context (ignoring any client-supplied `user_id`) and returns `404` instead of `403` so resource existence is not leaked.
- **Rate limiting:** Middleware order is `RequestID -> Logging -> Recover -> RateLimiter -> Auth -> Role`. The limiter runs at 2 req/s (burst 10) per IP using `r.RemoteAddr` (ignoring `X-Forwarded-For`), guarded by a `sync.Mutex` with a background goroutine evicting entries idle for over 10 minutes.
- **Integer money:** Amounts are stored as `BIGINT` (`amount_paise`) rather than floating-point numbers.
- **Container hygiene:** Multi-stage Docker build running as non-root `appuser`.
