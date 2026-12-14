# Eneba Marketplace

A small React + TypeScript frontend and Go REST API for the internship assignment.

## Screenshots

### Screenshot 1
![Eneba Marketplace Screenshot 1](Screenshots/Screenshot%202026-12-03%20143606.png)

### Screenshot 2
![Eneba Marketplace Screenshot 2](Screenshots/Screenshot%202026-12-03%20143513.png)

## Requirements

- Node.js 22.18+ (including native TypeScript test support)
- pnpm 9 or newer
- Go 1.27.5 or newer
- PostgreSQL 16 or newer (local installation or Docker)

## Run locally

Make sure your local PostgreSQL server is running and create a database named `eneba` if it does not already exist. The schema and sample catalog are applied when the Go API starts.

If you prefer Docker instead of your local installation, start a separate PostgreSQL instance from the project directory:

```powershell
$env:POSTGRES_DB = "eneba"
$env:POSTGRES_USER = "eneba"
$env:POSTGRES_PASSWORD = [System.Net.NetworkCredential]::new("", (Read-Host "Enter POSTGRES_PASSWORD" -AsSecureString)).Password
docker compose up -d postgres
```

Open two terminals from the project directory.

Terminal 1, start the API in PowerShell. Use the masked prompts with a local database URL and local encryption key. See SECURITY.md before deployment.

```powershell
cd backend
$env:DATABASE_URL = [System.Net.NetworkCredential]::new("", (Read-Host "Enter DATABASE_URL" -AsSecureString)).Password
$env:KEY_ENCRYPTION_KEY = [System.Net.NetworkCredential]::new("", (Read-Host "Enter KEY_ENCRYPTION_KEY" -AsSecureString)).Password
go run .
```

Generate `KEY_ENCRYPTION_KEY` once using a cryptographically secure random generator, encoded as standard Base64 for exactly 32 random bytes. Keep the same value across restarts and deployments; losing or changing it makes encrypted seller inventory and purchased keys unreadable. Set it as a local environment variable and as a secret environment variable on Render. Never commit it or put it in the Dockerfile. Existing plaintext inventory and order keys are encrypted transactionally during API startup before requests are served; startup stops if the secret is missing, malformed, or cannot decrypt existing encrypted keys.

If you started PostgreSQL with Docker Compose, use the same `POSTGRES_USER`, `POSTGRES_PASSWORD`, and `POSTGRES_DB` values from the previous step in `DATABASE_URL` and percent-encode URL components.

The API creates the schema and seeds the sample products and homepage blocks on startup.

The Go HTTP server uses a 5-second header read timeout, 30-second total request read and response write timeouts, and a 60-second keep-alive idle timeout. On `SIGINT` or `SIGTERM`, it allows active requests up to 10 seconds to finish before forcing connections closed.

Terminal 2, install frontend dependencies once and start Vite:

```sh
cd frontend
pnpm install
pnpm dev
```

Open the local URL printed by Vite. Its `/api` requests are proxied to the Go server on port 8080.

## Deploy to Render with Docker

This repository includes a root `Dockerfile` that builds the React frontend and Go API into one web service. The Go server serves the built frontend, its static assets, and the SPA routes from that service. PostgreSQL remains a separate managed database.

1. Push the project to a GitHub repository.
2. In Render, create a PostgreSQL database and a new **Web Service** connected to the repository.
3. Choose **Docker** as the runtime and leave the Dockerfile path as `./Dockerfile` at the repository root.
4. Add `DATABASE_URL` using the database's **internal** connection URL and add `KEY_ENCRYPTION_KEY` as a secret environment variable. Keep both out of the Dockerfile and repository. Use one stable encryption key for every instance and deployment. Set `TRUST_RENDER_PROXY=true` on a public Render web service so authentication limits use Render's sanitized `CF-Connecting-IP` header; leave it unset for direct/local hosting.
5. Deploy. Render supplies `PORT` to the container; the server listens on that value and defaults to `8080` for local runs.

The service applies the PostgreSQL schema and seeds the sample products and homepage content during startup. The database is persistent across web-service redeployments. Use Render's internal database URL when both services are in the same region. Keep the database and application in the same region to use that private connection.

To review the deployment, open the public `onrender.com` service URL and check `/api/health`. No payment provider or real charges are used by this demo.

## Current scope

- React + TypeScript app shell
- Go API backed by PostgreSQL, with health, product list, product detail, search, and simulated checkout endpoints
- Account registration, sign in, and sign out with hashed passwords and server-side sessions
- Key-seller dashboard for posting and editing EUR listings, reviewing sales and order details, and removing listings, with key inventory tracked in PostgreSQL
- Per-account demo wallet with simulated top-ups, purchase debits, seller credits, and transaction history
- Account activity with order history and purchase issue reports, plus password settings
- Verified product reviews that can be submitted once per completed purchase item
- Admin ticket queue with search, status moderation, and buyer-visible resolution notes
- Database-backed admin console with marketplace metrics, user/seller controls, product moderation, order cancellation, refund decisions and audit history
- PostgreSQL-backed background queue with priorities, duplicate-job protection, worker-safe claiming, retries, failure history, and admin monitoring
- Scheduled marketplace price analytics with separate immutable seller-offer histories, product low/average/high snapshots, period statistics, insights, and product-page charts
- Checkout requires a signed-in account; saved orders are linked to that account
- Database driven homepage blocks for the hero, categories, recommended products, and marketplace highlights
- Vite development proxy between the frontend and API
- Store page with platform and region filters plus price sorting
- Product detail route for every sample product, with placeholder seller offers
- Search by product name, category, or platform, including basic typo tolerance
- Local browser cart with offer removal and server-validated demo checkout
- PostgreSQL schema for products, offers, users, sessions, orders, and order items

Products, sample sellers, and homepage blocks are seeded into PostgreSQL when the API starts. New orders receive unique `EN-` identifiers. Seller accounts can add offers to catalog products and paste multiple keys, one per line; each purchase consumes one available key and removes the offer when its stock reaches zero. Buyers use simulated wallet funds, and seller proceeds are credited to the seller's wallet. Buyers can see their orders in Activity, submit issue reports, and request a refund. Admins can moderate these requests in the console; approved demo refunds and admin cancellations return the order total to the buyer and reverse seller proceeds in the same database transaction. If a seller has already spent part of those proceeds, the action is rejected without changing balances or order status. A delivered digital key remains consumed because the demo cannot verify whether it has been redeemed. Admin actions are recorded in the audit log. Demo top-ups do not charge a payment method. Real payment processing is not implemented. Accounts are assigned the buyer role at registration; use the SQL below to promote accounts.

The API worker queues wishlist price scans, order/seller in-app notices, refund status notices, and expired-session cleanup. Orders, inventory, and wallet changes stay transactional; notifications run after checkout. Email delivery is not configured in this demo. Admins can monitor, inspect, retry, and cancel eligible jobs from the Background jobs section.

To promote a registered account to a key seller in pgAdmin's Query Tool, run:

```sql
UPDATE users
SET role = 'key_seller'
WHERE email = LOWER('seller@example.com');
```

Replace the example address with the account's registered email. `UPDATE 1` confirms that the role changed.

To make a registered account an admin, run:

```sql
UPDATE users
SET role = 'admin'
WHERE email = LOWER('admin@example.com');
```

Replace the example address with the registered account's email. `UPDATE 1` confirms the account was promoted. Refresh the site or sign in again to show the Admin panel link.

Render's free Postgres databases expire after 30 days, so export or upgrade the database if you need to keep its data beyond the review period.

## Before submission

- Publish this repository and provide its GitHub URL.
- Deploy the app and provide its public URL.
- Export prompts and responses, redact all credentials and private data including screenshots and tool output, then review the sanitized copy before sharing. Never submit the raw export. Follow SECURITY.md for previously exposed secrets.

## Checkout retries

POST /api/checkout requires authentication and one Idempotency-Key header. Generate a fresh UUID per purchase and keep it for every retry of the same ordered cart and acknowledgement. Clients must retain it through timeouts, lost responses and ambiguous server errors. Never automatically switch to a new key on failure. Keys use 1 to 128 ASCII letters, digits, periods, underscores, colons or hyphens.

A completed retry returns HTTP 200 with the original receipt and purchase-time balance. Refresh account state for the current balance. Changed payloads and reversed orders return 409. Missing or invalid keys return 400. Insufficient balance returns 402. A rolled-back transaction consumes neither funds nor the key. A distinct key represents another purchase. Existing orders without keys cannot be replayed.

Apply backend/schema.sql before serving traffic if external migrations are enabled. Otherwise startup applies the migration. Drain old API instances and deploy the updated client and server together. Old servers ignore the header and old clients must refresh before purchasing. The new unique index can block writes during creation. Plan a maintenance window for large order tables.

Checkout uses HTTPS or localhost, Web Locks, crypto.randomUUID and local storage to coordinate browser tabs and preserve pending attempts. After losing browser storage or switching devices, check account activity before trying another purchase. Pending keys are scoped to the buyer and ordered cart. Database protection persists while the order and user association exist.

Run go test -count=1 -run TestCheckout ./... from backend with TEST_DATABASE_URL pointing only to a disposable PostgreSQL database with test in its name and permission to create schemas and pg_trgm. Without that setting integration cases skip.

## Monetary values

Go Money and frontend bigint values count cents. PostgreSQL already stores exact major units in NUMERIC(10,2). Keep those columns unchanged. No data rewrite, multiplication or rounding of historical rows is required. Existing rows up to 99,999,999.99 retain their original values. Do not send cent counts to the API or write them directly to SQL. PostgreSQL can round higher-precision direct writes, so other writers must enforce the same precision checks before insertion.

Deploy this API with the updated frontend. Monetary response fields, including balances, totals, prices, wallet entries, price history and revenue, are now decimal strings such as "12.30" or null if unavailable. Counts, ratings and percentage changes remain numbers. External clients must consume these strings using exact decimal parsing. Clear stale frontend bundles and cached API responses during rollout.

For inputs use a decimal string with one to eight whole digits and optionally one or two digits after the decimal point. Plain JSON numbers with the same spelling are accepted for older clients. Negative amounts, exponents, whitespace in strings, excess precision and overflow are rejected. Zero clears an alert threshold. Seller prices must be positive. Top-ups are limited to 5.00 through 500.00 EUR.

Checkout charges EUR using locked server-side offers. Each cart entry is one unit. Totals and wallet movements are exact. Top-up bonuses, price averages and display currency conversions round once to the nearest cent, ties up. Display rates are fixed integer ratios of 100 EUR to 108 USD to 85 GBP. Conversion is for display only. Signed price changes round to one decimal percentage point, ties away from zero.

Run go test -count=1 ./... in backend with the dedicated test database described above. Run node --experimental-strip-types --test money.test.mjs in frontend on Node 22.6 or newer with TypeScript stripping support.

## Public seller identity

The seller dashboard lets authenticated sellers and admins read and update their own public display name through GET and PATCH /api/seller/profile. The only profile field is displayName. Names are case-insensitively unique across accounts. Use 3–32 ASCII letters or digits with internal spaces, hyphens or underscores. Seller- is reserved for generated names. Avoid personal details.

Catalog responses keep the seller field as a string. An account receives a random public alias independent of its private email. Current listings follow renames. Order items keep a snapshot and reference the seller by ID for notifications and sales history. Never use a display name as an account identifier.

Before rollout back up the database, test the migration on a restored copy and drain old writers. The normal migration applies backend/schema.sql. For external migrations apply it before starting the new service. Allow time for the users table rewrite, uniqueness index and historical backfill. Verify the runtime role can read public_offers and lock offers through that view, including the UPDATE privilege needed for SELECT FOR UPDATE. Verify profile updates and checkout with the actual runtime role.

Existing account-owned listings retain seller_id. Historical items are linked when the earlier email matches the credited seller on that order. Unmatched email labels are anonymized without guessing ownership. Reconcile unresolved historical sales against restricted pre-migration records. Existing fictional catalog brands remain intact. Clear cached catalog and search responses and restrict historical exports, logs and backups. Email-like searches are filtered from suggestions and conventional email addresses in review text are masked. Free-form content still needs moderation.
