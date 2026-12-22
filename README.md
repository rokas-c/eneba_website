# Eneba Marketplace

A digital game key marketplace built for the Eneba internship assignment. Compare offers for the same game, check the activation region and buy a key with a simulated wallet. The project includes separate tools for sellers and administrators.

**React 19 · TypeScript · Vite · Go · PostgreSQL**

![Marketplace homepage with featured games and recommendations from the sample catalog](docs/screenshots/home.jpg)

## From search to checkout

Search by title, category or platform. The store supports typo-tolerant suggestions, platform and region filters, and price sorting. A product page shows each seller’s price, delivery details and price history.

| Browse the catalog | Compare offers for Neon Rally |
| :---: | :---: |
| [![Desktop store with filters and game covers](docs/screenshots/store.jpg)](docs/screenshots/store.jpg) | [![Neon Rally on PS5 with two offers for the EU region](docs/screenshots/product.jpg)](docs/screenshots/product.jpg) |

| Mobile homepage | Store filters | Shopping cart |
| :---: | :---: | :---: |
| ![Mobile recommendations](docs/screenshots/mhome.jpg) | ![Platform and region filters on a phone](docs/screenshots/mstore.jpg) | ![A Neon Rally offer in the cart before checkout](docs/screenshots/mcart.jpg) |

Screenshots use the local sample catalog. Wallet deposits, purchases and refunds are simulated. No real money changes hands.

## Try the demo

1. Open **Store**, search for **Neon Rally** and compare the two PlayStation 5 offers. Check the activation region before adding one to the cart.
2. Register a local account, add demo funds to the wallet and complete checkout. The server verifies the selected offer and available inventory.
3. Open **Activity** to find the order. Buyers can review a purchased item, report an issue or request a refund.

| Role | What you can do |
| --- | --- |
| Buyer | Save wishlist items, set price alerts, manage wallet funds and view purchases. |
| Key seller | Choose a public seller name, list keys in EUR, update offers and track sales. |
| Administrator | Moderate products and accounts, resolve tickets, manage refunds and inspect audit records and background jobs. |

## Run locally

Use **Node.js 22.18+**, **pnpm 9+**, **Go 1.27.5+** and **PostgreSQL 16+** with `pg_trgm` available. Run the following commands from the repository root.

> [!IMPORTANT]
> Use a dedicated local database and new development credentials. The repository’s [security notice](SECURITY.md) records an open incident and a release hold. Review it before any deployment.

### 1. Prepare PostgreSQL

Create an empty local database named `eneba`. Alternatively, start the database service in [docker-compose.yml](docker-compose.yml) from PowerShell. It binds to `127.0.0.1:5432`, so use only one database server on that port.

```powershell
$env:POSTGRES_DB = "eneba"
$env:POSTGRES_USER = "eneba"
$env:POSTGRES_PASSWORD = [System.Net.NetworkCredential]::new("", (Read-Host "Local database password" -AsSecureString)).Password
docker compose up -d postgres
```

### 2. Start the API

Set `DATABASE_URL` to the connection URI for that database. Percent-encode the username and password if needed. Generate `KEY_ENCRYPTION_KEY` once from 32 cryptographically random bytes encoded in standard Base64. Store it privately and reuse it across restarts. Losing it makes encrypted inventory and purchased keys unreadable.

The Go process reads environment variables directly. [`.env.example`](.env.example) lists the settings. Use the masked PowerShell prompts below or inject the variables from your local secret manager.

```powershell
cd backend
$env:DATABASE_URL = [System.Net.NetworkCredential]::new("", (Read-Host "DATABASE_URL" -AsSecureString)).Password
$env:KEY_ENCRYPTION_KEY = [System.Net.NetworkCredential]::new("", (Read-Host "KEY_ENCRYPTION_KEY" -AsSecureString)).Password
go run .
```

On startup the API applies [the schema](backend/schema.sql), migrates stored keys and seeds the sample products, sellers and homepage. Check [API health](http://localhost:8080/api/health) before starting the client.

### 3. Start the frontend

Open a second terminal at the repository root.

```sh
cd frontend
pnpm install --frozen-lockfile
pnpm dev
```

Open the address printed by Vite. Its development proxy forwards `/api` requests to port `8080`. Use localhost or HTTPS for the browser checkout flow.

<details>
<summary>Try the seller and admin dashboards locally</summary>

New accounts start as buyers. Register two test accounts, then substitute their email addresses in these queries against your local database.

```sql
UPDATE users SET role = 'key_seller' WHERE email = LOWER('seller@example.com');
UPDATE users SET role = 'admin' WHERE email = LOWER('admin@example.com');
```

Each statement should update one row. Sign in again to see the new dashboard. Sellers can paste one sample key per line. Each sale consumes one key and the listing disappears when it runs out.

</details>

## Tests and build

| Directory | Command | Purpose |
| --- | --- | --- |
| `frontend/` | `pnpm build` | Type-check and build the client into `dist/`. |
| `frontend/` | `node --experimental-strip-types --test money.test.mjs` | Check decimal parsing and calculations. |
| `backend/` | `go test -count=1 ./...` | Run Go tests, including integration cases when configured. |
| `backend/` | `go test -count=1 -run TestCheckout ./...` | Focus on checkout and retries. |

Database integration tests require `TEST_DATABASE_URL` pointing to a **disposable** PostgreSQL database with `test` in its name and permission to create schemas and `pg_trgm`. Those cases skip when the variable is unset.

## How purchases work

The API locks the selected offers and records the order, key allocation and wallet transfers in one database transaction. A refund or cancellation reverses the wallet transfers only if the seller still has enough funds. Delivered keys stay consumed because the marketplace cannot verify redemption.

A PostgreSQL job queue handles wishlist scans, in-app notifications, session cleanup and price analytics. Admins can inspect failed jobs and retry or cancel eligible work. The demo does not send email.

## Engineering notes

<details>
<summary>Checkout retries</summary>

`POST /api/checkout` requires authentication and one `Idempotency-Key` header. Generate a fresh UUID per purchase and keep it for every retry of the same ordered cart and acknowledgement. Clients must retain it through timeouts, lost responses and ambiguous server errors. Never automatically switch to a new key on failure. Keys use 1 to 128 ASCII letters, digits, periods, underscores, colons or hyphens.

A completed retry returns HTTP 200 with the original receipt and purchase-time balance. Refresh account state for the current balance. Changed payloads and reversed orders return 409. Missing or invalid keys return 400. Insufficient balance returns 402. A rolled-back transaction consumes neither funds nor the key. A distinct key represents another purchase. Existing orders without keys cannot be replayed.

Apply `backend/schema.sql` before serving traffic if external migrations are enabled. Otherwise startup applies the migration. Drain old API instances and deploy the updated client and server together. Old servers ignore the header and old clients must refresh before purchasing. The new unique index can block writes during creation. Plan a maintenance window for large order tables.

Checkout uses HTTPS or localhost, Web Locks, `crypto.randomUUID` and local storage to coordinate browser tabs and preserve pending attempts. After losing browser storage or switching devices, check account activity before trying another purchase. Pending keys are scoped to the buyer and ordered cart. Database protection persists while the order and user association exist.

</details>

<details>
<summary>Monetary values</summary>

Go Money and frontend bigint values count cents. PostgreSQL already stores exact major units in NUMERIC(10,2). Keep those columns unchanged. No data rewrite, multiplication or rounding of historical rows is required. Existing rows up to 99,999,999.99 retain their original values. Do not send cent counts to the API or write them directly to SQL. PostgreSQL can round higher-precision direct writes, so other writers must enforce the same precision checks before insertion.

Deploy this API with the updated frontend. Monetary response fields, including balances, totals, prices, wallet entries, price history and revenue, are now decimal strings such as "12.30" or null if unavailable. Counts, ratings and percentage changes remain numbers. External clients must consume these strings using exact decimal parsing. Clear stale frontend bundles and cached API responses during rollout.

For inputs use a decimal string with one to eight whole digits and optionally one or two digits after the decimal point. Plain JSON numbers with the same spelling are accepted for older clients. Negative amounts, exponents, whitespace in strings, excess precision and overflow are rejected. Zero clears an alert threshold. Seller prices must be positive. Top-ups are limited to 5.00 through 500.00 EUR.

Checkout charges EUR using locked server-side offers. Each cart entry is one unit. Totals and wallet movements are exact. Top-up bonuses, price averages and display currency conversions round once to the nearest cent, ties up. Display rates are fixed integer ratios of 100 EUR to 108 USD to 85 GBP. Conversion is for display only. Signed price changes round to one decimal percentage point, ties away from zero.

</details>

<details>
<summary>Public seller identity</summary>

The seller dashboard lets authenticated sellers and admins read and update their own public display name through `GET` and `PATCH /api/seller/profile`. The only profile field is `displayName`. Names are case-insensitively unique across accounts. Use 3–32 ASCII letters or digits with internal spaces, hyphens or underscores. Seller- is reserved for generated names. Avoid personal details.

Catalog responses keep the seller field as a string. An account receives a random public alias independent of its private email. Current listings follow renames. Order items keep a snapshot and reference the seller by ID for notifications and sales history. Never use a display name as an account identifier.

Before rollout back up the database, test the migration on a restored copy and drain old writers. The normal migration applies `backend/schema.sql`. For external migrations apply it before starting the new service. Allow time for the users table rewrite, uniqueness index and historical backfill. Verify the runtime role can read `public_offers` and lock offers through that view, including the UPDATE privilege needed for SELECT FOR UPDATE. Verify profile updates and checkout with the actual runtime role.

Existing account-owned listings retain `seller_id`. Historical items are linked when the earlier email matches the credited seller on that order. Unmatched email labels are anonymized without guessing ownership. Reconcile unresolved historical sales against restricted pre-migration records. Existing fictional catalog brands remain intact. Clear cached catalog and search responses and restrict historical exports, logs and backups. Email-like searches are filtered from suggestions and conventional email addresses in review text are masked. Free-form content still needs moderation.

</details>

<details>
<summary>Docker and Render configuration</summary>

The [Dockerfile](Dockerfile) builds the Vite client and Go binary into one non-root container. The Go server serves the API, static files and client-side routes. Compose starts only PostgreSQL.

Keep the [release hold](SECURITY.md) in place until the incident owner clears it. For an approved Render deployment, use the root Dockerfile and a separate managed PostgreSQL instance in the same region. Supply the internal database URL as `DATABASE_URL` and the same private `KEY_ENCRYPTION_KEY` to every instance. Never bake either value into the image. Back up the database before migrations.

Render provides `PORT`. The local default is 8080. Enable `TRUST_RENDER_PROXY=true` only behind Render’s trusted proxy. Leave it unset for direct hosting. Verify `/api/health` after startup.

Set `SCHEMA_MANAGED_EXTERNALLY=true` only after applying [backend/schema.sql](backend/schema.sql) separately. Startup still migrates stored keys and seeds the catalog. Keep a stable encryption key across redeployments.

The HTTP server allows 5 seconds to read headers, 30 seconds for request reads and response writes, and 60 seconds for idle connections. On SIGINT or SIGTERM, active requests have up to 10 seconds to finish.

</details>

For assignment review, share only sanitized exports. Remove credentials, private data and sensitive screenshots from any submission. Follow [SECURITY.md](SECURITY.md) for prior disclosures.
