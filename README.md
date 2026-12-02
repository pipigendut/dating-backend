# Dating App Backend

A high-performance, scalable backend for a dating application built with Go, adhering to the principles of Clean Architecture.

## 🚀 Tech Stack

- **Language**: [Go](https://go.dev/) (1.26+)
- **Web Framework**: [Gin Gonic](https://github.com/gin-gonic/gin)
- **ORM**: [GORM](https://gorm.io/)
- **Database**: [PostgreSQL](https://www.postgresql.org/) (PostGIS enabled)
- **Cache**: [Redis](https://redis.io/)
- **Documentation**: [Swaggo](https://github.com/swaggo/swag)
- **Utilities**: JWT for auth, Bcrypt for password hashing.

## 🏗 Architecture

This project follows **Clean Architecture** to ensure separation of concerns, scalability, and ease of testing.

```mermaid
graph TD
    A[Delivery Layer / HTTP] --> B[Service Layer / Business Logic]
    B --> C[Repository Layer / Data Access]
    C --> D[Domain Layer / Entities]
    B --> D
```

### Layer Responsibilities

- **`internal/entities`**: Core business models (User, Profile, Photo).
- **`internal/services`**: Business logic orchestration.
- **`internal/repository`**: Data persistence interfaces and GORM implementations.
- **`internal/delivery/http`**: HTTP handlers, requests/responses DTOs.
- **`pkg`**: Shared utilities (Auth, JWT, etc.).

## 📁 Project Structure

```text
cmd/
├── migrate/           # Database migration tool
├── seed/              # Master data seeder
└── app/               # Main entry point (runs all versions)

internal/
├── background/        # Asynq task routers and job definitions
├── chat/              # WebSocket hub and communication logic
├── delivery/
│   └── http/
│       ├── dto/       # Shared and versioned DTOs
│       ├── handler/   # Versioned handlers (v1, v2)
│       └── middleware/# Auth, Anti-cheat, Cache
├── entities/          # Core domain models
├── infra/             # Core infrastructure (S3, FCM, ML, Postgres, Redis)
├── providers/         # External service providers
├── repository/        # Data access layer
├── routes/            # Global and versioned route registration
└── services/          # Pure business logic layer
```

## 🔑 Key Features

- **Authentication System**:
  - Google OAuth Login with automatic **Account Linking**.
  - Email & Password Login/Registration.
  - JWT-based session management.
- **Standardized API Responses**: Centralized response envelope for consistency.
- **Scalable HTTP Layer**: Handlers and DTOs grouped by resource.
- **Database Migrations**: Versioned SQL migrations using `golang-migrate`.

## 🛠 Getting Started

### Prerequisites

- [Docker](https://www.docker.com/) & [Docker Compose](https://docs.docker.com/compose/)
- [Go](https://go.dev/doc/install) (1.20+)

### Setup

1. **Clone the repository**:
   ```bash
   git clone <repo-url>
   cd dating-backend
   ```

2. **Configure Environment Variables**:
   Copy the example environment file and adjust the values (especially database credentials).
   ```bash
   cp .env.example .env
   ```

3. **Start Infrastructure**:
   ```bash
   docker compose -f .docker/docker-compose.yml up -d
   ```

4. **Install Dependencies**:
   ```bash
   go mod tidy
   ```

5. **Database Migrations & Seeding**:
   Migrations and seeding are now manual. Refer to the commands below:
   ```bash
   # Run all pending migrations
   go run cmd/migrate/main.go up

   # Undo the last migration (one step only)
   go run cmd/migrate/main.go down

   # Seed master data
   go run cmd/seed/main.go
   ```

6. **Run the Application**:
   ```bash
   go run cmd/app/main.go
   ```

## 📖 API Documentation

The project uses Swagger UI with per-version documentation.

| Version | URL |
| :--- | :--- |
| **V1** | [http://localhost:8080/swagger/index.html](http://localhost:8080/swagger/index.html) |

Use the **"Select a definition"** dropdown at the top right of the Swagger UI to switch between API versions. Defaults to **V1 - Current**.

### Regenerate Swagger Docs

```bash
# Regenerate docs (run from project root)
make docs
```

## 🌐 Environment & Development

This project supports separate **development** and **production** environments.

### 🏁 Running the App

Using the **Makefile**:
- **Development**: `make dev` (uses `.env`)
- **Production**: `make prod` (uses `.env.production`)

Both files are created from the single `.env.example`. When `.env.<APP_ENV>` exists it takes precedence, and `.env` fills in anything it leaves unset.

### 🛠 Development with ngrok

Whenever you restart ngrok, you must update the tunnel URLs:

1.  **Backend**: Update `BASE_URL` in `dating-backend/.env` and restart with `make dev`.
2.  **Mobile**: Update `EXPO_PUBLIC_API_URL` in `dating-mobile/.env.development`.
3.  **Mobile Switch**: Use `npm run start:dev` to load the development environment.

## 🛡 Admin API

The admin dashboard has its own API under `/api/admin`, separate from the mobile API under `/api/v1`:

| | URL | Code |
|---|---|---|
| Mobile | `/api/v1/...` | `router/mobile/v1`, `internal/delivery/http/{handler,dto}/mobile/v1` |
| Admin | `/api/admin/...` | `router/admin`, `internal/delivery/http/{handler,dto}/admin`, `internal/services/admin` |

**Accounts.** Admins are not app users: they live in the `admins` table, sign in at `POST /api/admin/auth/login`, and get their own tokens (signed with `ADMIN_JWT_SECRET`, a different audience), so an app token never works on the admin API and vice versa. Access tokens last 15 minutes; refresh tokens are rotated on every use, and replaying a used one ends all of that admin's sessions. Five wrong passwords lock an account for 15 minutes.

**Two-factor authentication (mandatory).** A correct password returns only an MFA token (5 minutes). The admin then enters a TOTP code from any authenticator app (`POST /api/admin/auth/2fa/verify`, or a single-use recovery code instead), or, without 2FA yet, sets it up: `/auth/2fa/setup` returns the secret and QR code, `/auth/2fa/activate` confirms a code, signs in and returns 10 recovery codes. Wrong codes count towards the same lock as wrong passwords, and a code works once. Secrets are stored encrypted with `ADMIN_TOTP_KEY` (required in production; changing it makes everyone set 2FA up again). A super admin can reset another admin's 2FA (`POST /api/admin/admins/:id/2fa/reset`): that admin is signed out and sets it up again on their next sign-in.

**Roles and permissions.** Each admin has one role; a role grants permissions (`role_permissions`). Permissions are defined in code (`internal/rbac`) and each route names the one it needs (`router/admin/routes.go`). A role with `is_super = true` holds every permission, including future ones. Only a super admin can create, edit or assign a super role, a non-super admin can only grant permissions they hold, and the last active super admin cannot be removed. Permissions are reloaded on every request, so role changes and deactivation apply immediately.

**First super admin.** `go run ./cmd/seed` creates the roles Super Admin, Admin and Moderator and a super admin from `SUPERADMIN_EMAIL` / `SUPERADMIN_PASSWORD` (a password is generated and printed when empty). Re-seeding never changes an existing admin or role.

**Audit log.** Every change made through the admin API is recorded in `admin_audit_logs` and can be read at `GET /api/admin/audit-logs`.

**Face verification (KYC).** The app config `face_verification_mode` decides who verifies a selfie: `auto_onnx` (the ONNX face matcher, immediately), `auto_mock` (approves every selfie) or `manual` (an admin, from the dashboard's queue). It can be changed from the dashboard without a restart. The ONNX model is loaded on the first selfie, not at startup: if it is missing, the request fails with 503, the cause is logged, and the attempt is not counted against the daily limit. The app uploads the selfie with purpose `verification_selfie`, submits it at `POST /api/v1/users/verifications` and polls `GET /api/v1/users/verifications/latest`.

Swagger: `/swagger/index.html`, then pick "Admin" in the definition selector.

## 🖼 Media & Storage

Every uploaded file (photos, videos, GIFs, ...) is one row in the `media` table. Features never keep their own URL columns: they reference `media.id` (profile photos do so through `photos.media_id`).

### Upload flow

All features share one flow. The file goes straight from the client to storage; the API never proxies it.

1. `POST /api/v1/media/uploads` with `{ purpose, mime_type, size_bytes }`. The API checks the purpose's policy and returns `{ media_id, upload_url, method, headers }`.
2. The client sends the file to `upload_url` with that method and those headers. The declared type and size are part of the URL's signature.
3. `POST /api/v1/media/uploads/{media_id}/complete`. The API verifies the stored file (size, type, actual content) and marks the media ready.
4. The client passes `media_id` to the feature, for example `photos: [{ media_id, is_main }]` on profile update or registration.

Before registration, use `/api/v1/media/public-uploads` instead; it only accepts purposes that allow anonymous uploads.

Chat attachments use the same flow with purpose `chat_attachment`, then a `SEND_MESSAGE` WebSocket event with `message_type` `image` or `video` and the `media_id` in its payload. Received messages and message history carry a `media` object (`kind`, `mime_type`, `url`, size and dimensions).

Media that nothing refers to is purged after 24 hours: uploads never attached to anything, and attachments whose message was deleted.

### Policies

What each feature may upload lives in one place, `mediaPolicies` in `internal/services/media_service.go`:

| Purpose | Visibility | Limit | Types |
|---|---|---|---|
| `profile_photo` | public | 10 MB | JPEG, PNG, WebP |
| `event_cover` (admin) | public | 5 MB | JPEG, PNG, WebP |
| `announcement_image` (admin) | public | 5 MB | JPEG, PNG, WebP, GIF |
| `payment_method_icon` (admin) | public | 1 MB | JPEG, PNG, WebP |
| `chat_attachment` | private | 50 MB | JPEG, PNG, WebP, GIF, MP4, MOV, WebM |
| `verification_selfie` | private | 10 MB | JPEG, PNG, WebP |

Files are stored as `<visibility>/<purpose>/<year>/<month>/<media id><ext>`, e.g. `public/profile_photo/2026/11/<id>.jpg` and `private/chat_attachment/2026/11/<id>.mp4`. Public and private media share one bucket, which stays private: only the `public/` prefix is opened to the world (an Oracle pre-authenticated request for objects with prefix `public/`, an S3 bucket policy on `public/*`), and its base URL is the storage's `PUBLIC_URL`. Never make the whole bucket public, or `private/` (chat attachments, verification selfies) becomes readable too.

Public media is served from the storage's `PUBLIC_URL`; private media (and public media on a storage without a `PUBLIC_URL`) through short-lived signed URLs. To let a feature accept a new kind of file, add or edit its entry there.

### Storage providers

Each storage provider is configured in `.env` with its own variables (see `.env.example`): `S3_*` for AWS S3 (or another S3-compatible service through `S3_ENDPOINT`), `GCS_*` for Google Cloud Storage (interoperability HMAC keys) and `ORACLE_*` for Oracle Object Storage (Customer Secret Keys). A provider is set up when its bucket is set. The `media_public_storage` and `media_private_storage` app configs pick where new uploads go (`s3`, `gcs` or `oracle`), among the configured providers; admins switch them from the dashboard without a restart. Each media row records the provider it lives in, so several providers can be used side by side and switching only affects new uploads.

All three speak the S3 API through one driver. A provider is added in `internal/providers/storage/config.go`; one with a different API also needs a driver implementing `storage.Driver`.

The web app sends files to signed upload URLs from the browser, so each bucket needs CORS rules for the web app's origins (phones need none). `go run ./cmd/storage-cors` shows each storage's current rules and the wanted ones, built from `ALLOWED_ORIGINS`. Add `-apply` to write them; this replaces the bucket's existing rules. Run it again after changing `ALLOWED_ORIGINS`. The `.env` keys must be allowed to change bucket settings. For a provider that does not offer CORS through its S3 API, set the same rules in its console.

## 💳 Payments

Every purchase is an order in one ledger (`orders`), whatever the channel: web payments through a gateway, and App Store / Google Play purchases and renewals reported by a store. `payment_events` keeps every notification a provider sent. Products (`products`) are what is sold; plans say what a subscription gives.

Each payment method (QRIS, a bank's virtual account, the App Store…) is handled by exactly one provider, picked per method in the dashboard among the providers supporting it (`provider_methods`). A provider is usable once its credentials are in `.env` (see `.env.example`); the dashboard shows the others as not configured.

| Provider | Kind | Handles | Setup |
|---|---|---|---|
| Midtrans | gateway | QRIS, GoPay, ShopeePay, BCA/BNI/BRI/Permata VA, Mandiri Bill (Core API); cards (Snap) | `MIDTRANS_SERVER_KEY`, `MIDTRANS_ENVIRONMENT`; notification URL `<BASE_URL>/api/v1/payments/webhooks/midtrans` |
| RevenueCat | store | App Store, Google Play | `REVENUECAT_WEBHOOK_AUTH`; webhook URL `<BASE_URL>/api/v1/payments/webhooks/revenuecat` with that Authorization value |

Adapters live in `internal/payments/<provider>` and implement `payments.Gateway` or `payments.Store`; `initPaymentProviders` in `internal/bootstrap/service.go` registers those whose credentials are set. Adding a provider is an adapter, a row in `payment_providers` and its `provider_methods`; switching a method to it is a dashboard change.

## 🚦 Rate Limits

Counted in Redis (fixed windows, shared by every instance), in `internal/delivery/http/middleware/ratelimit.go`. Without Redis, or when Redis fails, requests are let through.

- **Per user** for signed-in routes: many phones share a carrier's address, so per-address limits are only for routes without a login (sign-in, registration, public uploads, group invite validation, admin sign-in).
- **Baseline:** every signed-in app request counts towards 300 per minute per user (`api`), on top of any route limit.
- **Defaults** are all in one table, `internal/ratelimit/defaults.go`: each scope, whom it counts (user or address) and how many hits per window. Routes only name a scope, e.g. `limit.For("swipe")`. A scope missing from the table stops the server at start (and fails `router/routetest`); a table entry no code uses fails `internal/ratelimit` tests. Examples: swipe 60/min, profile update 30/min, report 10/hour, verification 10/hour, purchases 10/min.
- **Changing a limit without a deploy:** dashboard → App configs → Rate limits. It saves overrides in the `rate_limits` app config, e.g. `{"profile-update": {"max": 60, "window_seconds": 120}}`; scopes not listed keep their default. They apply on the next request, on every instance (config sync). Unknown scopes and out-of-range values are refused when saved (max 1–1,000,000, window 1 s–24 h). `GET /api/admin/configs/rate-limits` lists every limit with its default and current value.
- **Chat messages:** 30 per minute and 300 per hour per user, over the WebSocket and the GIF endpoint alike (`ChatService`). Refused messages (blocked, closed) do not count.
- **Responses:** an over-limit request gets `429` with `Retry-After`; responses carry `X-RateLimit-Limit` and `X-RateLimit-Remaining`. Over the WebSocket, an `ERROR` event with `reason: "rate_limited"`, `code: 429` and `retry_after` (seconds).

## 📜 Logs

The server logs through `internal/logging` (Go's `log/slog`): every line has
a level, a component (payments, chat, auth…) and fields, never values
formatted into the message.

- **uuid.** Every piece of work has a UUID, written right after the level on
  each of its lines, with who made it (`user_id`, or `admin_id` on the
  dashboard) at the end:
  - an HTTP request: the client's `X-Request-ID` when it is a UUID, else a
    new one; it is sent back in the `X-Request-ID` response header, and one
    line is written when the response goes out (method, path, status,
    latency);
  - a queued task (notifications, emails, account cleanup): the uuid of the
    request or job that queued it, so you follow it from the request into the
    worker;
  - each run of a scheduled job (chat and media purges, order expiry,
    subscription reminders, config reload) and each WebSocket message: a new
    one.
  New kinds of work get theirs with `ctx = logging.Start(ctx)`.
- **Where.** The console: readable text in development, JSON lines in
  production. With `LOG_DIR`, one file per day as JSON lines,
  `app-YYYY-MM-DD.log`; files older than `LOG_RETENTION_DAYS` are removed.
  JSON keys come in a fixed order: `time`, `level`, `uuid`, `component`,
  `msg`, the fields, then `user_id`/`admin_id`. Durations are text (`1.2s`).
- **Levels** (`LOG_LEVEL`): error = something failed that should not;
  warn = expected trouble (a provider refused, a retry); info = notable
  events; debug = detail, including every SQL query. By default only failed
  and slow (over 200 ms) queries are written; query values only in
  development.

Finding things:

```bash
# Today's problems
jq 'select(.level=="ERROR" or .level=="WARN")' logs/app-$(date +%F).log
# Everything about one piece of work (e.g. the X-Request-ID the app got)
grep 9ebf122f-a057-400f-82a5-95a3082d9e6b logs/app-*.log | jq .
# One component, one level
jq 'select(.component=="payments" and .level=="ERROR")' logs/app-$(date +%F).log
```

In code: a package logger, `var logger = logging.Component("payments")`, and
the `*Context` methods so the uuid comes along:
`logger.WarnContext(ctx, "charge refused", "order", o.Number, "error", err)`.
Queue tasks with `logging.NewTask(ctx, …)` instead of `asynq.NewTask`, so
they keep the uuid.

## 🧪 Testing

```bash
make lint               # golangci-lint
make test               # unit tests (race detector on)
make test-integration   # unit tests + database tests against the dev Postgres
```

The database tests (swipe limits, matching, unmatch) need a real PostgreSQL. They run when `TEST_DATABASE_URL` is set and are skipped otherwise; `make test-integration` sets it to a separate `dating_test` database on the dev container, which is wiped and rebuilt from the migrations on each run. CI runs them against its own Postgres service.

## 🛠 Extra Commands

### Advanced Migrations
For more granular control over database migrations:

```bash
# Check current migration version
go run cmd/migrate/main.go version

# Roll back N migrations (e.g. -2 undoes the last two)
go run cmd/migrate/main.go step -2

# Run exactly 1 next migration step
go run cmd/migrate/main.go step 1

# Force a specific version (use this if the database is in a 'dirty' state)
go run cmd/migrate/main.go force <version_number>
```

## 🚀 Production Deployment (Docker Hub & VPS)

We use an optimized deployment strategy where the Go Backend is built locally on a Mac (Cross-Compiled to Linux AMD64) and pushed to Docker Hub as a highly minimalistic image (<50MB). To save space and bandwidth, we do not include large ML models (ONNX) into the image, but instead download and bind-mount them natively on the VPS Host.

### 1. Build & Push Image (Local / Macbook)

> `scripts/deploy_prod.sh` does all of this in one go without Docker Hub: it builds the image, copies it to the server and starts it. Both ways use the same image name, `dockerpipigendut/dating-backend:latest` (set `APP_IMAGE` to use another tag), which is what `.docker/docker-compose.prod.yml` runs.

1. Ensure the vendor dependencies and the exact Go version (`v1.26.0` & `onnxruntime_go v1.15.0`) are solid:
   ```bash
   go mod vendor
   ```
2. Build and push the image using Docker Buildx for Cross-Compilation Architecture (`linux/amd64`):
   ```bash
   docker buildx build \
     --platform linux/amd64 \
     -f .docker/Dockerfile.prod \
     -t dockerpipigendut/dating-backend:latest \
     --push \
     .
   ```

### 2. VPS Preparation (Host Server)

1. **SSH** into your Ubuntu Server and prepare the working directory:
   ```bash
   mkdir -p ~/app/.docker
   cd ~/app
   ```
2. Upload the necessary configuration and migration files from your Local Mac:
   ```bash
   # From Mac Terminal
   scp -i key.pem .docker/docker-compose.prod.yml ubuntu@<YOUR_VPS_IP>:~/app/.docker/
   scp -i key.pem .env.production ubuntu@<YOUR_VPS_IP>:~/app/
   scp -i key.pem firebase-service-account-prod.json ubuntu@<YOUR_VPS_IP>:~/app/
   scp -i key.pem ./scripts/setup_ml.sh ubuntu@<YOUR_VPS_IP>:~/app/setup_ml.sh
   ```
3. Prepare the Machine Learning directory inside the VPS natively (downloads the ONNX runtime library and model into `~/app/lib/face-verification/`):
   ```bash
   # From VPS Terminal
   cd ~/app
   bash setup_ml.sh
   ```

### Managed PostgreSQL and Redis

The database and Redis are managed services (e.g. DigitalOcean Managed PostgreSQL and Managed Valkey/Redis); the server runs only the app. In `.env.production`:

| Variable | Value |
|---|---|
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` | from the cluster's connection details (DigitalOcean uses port `25060` and user `doadmin`; create a `swipee` database) |
| `DB_SSLMODE` | `require` (managed databases only accept TLS) |
| `REDIS_HOST`, `REDIS_PORT`, `REDIS_USERNAME`, `REDIS_PASSWORD` | from the Redis/Valkey connection details (DigitalOcean: user `default`, port `25061`) |
| `REDIS_TLS` | `true` |

Add the VPS to each cluster's trusted sources, and keep automatic backups (and point-in-time recovery for PostgreSQL) on. `scripts/check_prod_env.sh` refuses an `.env.production` without TLS for either. No extension is needed: plain PostgreSQL 15+ works.

### 3. Deploy & Run

The compose file runs three containers from the app's image, in order: `migrate` (applies the migrations shipped in the image), `seed` (adds the configs, plans, payment methods and roles that are missing; it never changes what admins edited), then the app.

```bash
cd ~/app
# Pull the latest thin image from Docker Hub
sudo docker compose --env-file .env.production -f .docker/docker-compose.prod.yml pull

# Run everything in detached mode
sudo docker compose --env-file .env.production -f .docker/docker-compose.prod.yml up -d

# Check logs
sudo docker compose -f .docker/docker-compose.prod.yml logs -f
```

### Logs in production

Set in `.env.production`:

```bash
LOG_LEVEL=info
LOG_DIR=/app/logs
LOG_RETENTION_DAYS=14
```

The app writes one JSON-lines file per day to `/app/logs`, the `app_logs`
volume of `.docker/docker-compose.prod.yml`: it outlives deploys and the
files older than `LOG_RETENTION_DAYS` are removed by the app. The console
output (`docker compose logs`) has the same lines and is capped at 3 files
of 10 MB. If the directory cannot be written, the app says so and logs to
the console only.

```bash
# Today's problems
sudo docker compose -f .docker/docker-compose.prod.yml exec app \
  sh -c 'grep -E "\"level\":\"(ERROR|WARN)\"" logs/app-$(date +%F).log'
# One piece of work, by the error code a user reported (its uuid's start)
sudo docker compose -f .docker/docker-compose.prod.yml exec app sh -c 'grep 9ebf122f logs/app-*.log'
# Copy a day out to read it with jq
sudo docker compose -f .docker/docker-compose.prod.yml cp app:/app/logs/app-2026-12-01.log .
```

### 4. Native Nginx Reverse Proxy & SSL (VPS Host)

The backend runs inside Docker but exposes port `8080` locally (`127.0.0.1:8080`). To hook it to a domain with SSL, we install Nginx directly on the VPS Host (not inside Docker) to save RAM and CPU.

1. **Install Nginx & Certbot**:
   ```bash
   sudo apt update
   sudo apt install nginx python3-certbot-nginx
   ```

2. **Create Nginx Server Block**:
   Create a new file `/etc/nginx/sites-available/api.swipee` (Adjust the domain to yours):
   ```bash
   sudo nano /etc/nginx/sites-available/api.swipee
   ```
   Paste this optimized reverse-proxy configuration:
   ```nginx
   server {
       listen 80;
       server_name api.swipee.pipigendut.space; # CHANGE THIS TO YOUR DOMAIN

       location / {
           proxy_pass http://127.0.0.1:8080;
           proxy_http_version 1.1;
           proxy_set_header Upgrade $http_upgrade;
           proxy_set_header Connection 'upgrade';
           proxy_set_header Host $host;
           proxy_set_header X-Real-IP $remote_addr;
           proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
           proxy_cache_bypass $http_upgrade;
       }
   }
   ```

3. **Enable and Restart Nginx**:
   ```bash
   sudo ln -s /etc/nginx/sites-available/api.swipee /etc/nginx/sites-enabled/
   sudo nginx -t
   sudo systemctl reload nginx
   ```

4. **Generate Auto-Renewing SSL Certificate (HTTPS)**:
   ```bash
   sudo certbot --nginx -d api.swipee.pipigendut.space
   ```
   *(Certbot will automatically edit your Nginx config to serve HTTPS on port 443).*


### Seeding

Every deploy runs the seeder (the `seed` container) before the app starts. It adds only what is missing: app configs, plans with their starting features (a plan is seeded once; admins edit it afterwards), products, payment providers and methods, promotions, admin roles and the super admin. With `APP_ENV=development` some configs get quicker values (see `devConfigs` in `internal/infra/seeds/configs.go`). Values already in the database keep theirs: change them in the dashboard.