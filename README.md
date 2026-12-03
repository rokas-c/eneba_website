# Eneba Marketplace

A small React + TypeScript frontend and Go REST API for the internship assignment.

## Screenshots

### Screenshot 1
![Eneba Marketplace Screenshot 1](Screenshots/Screenshot%202026-12-03%20143606.png)

### Screenshot 2
![Eneba Marketplace Screenshot 2](Screenshots/Screenshot%202026-12-03%20143513.png)

## Requirements

- Node.js 20.19+ or 22.12+
- pnpm 9 or newer
- Go 1.22 or newer
- PostgreSQL 16 or newer (local installation or Docker)

## Run locally

Make sure your local PostgreSQL server is running and create a database named `eneba` if it does not already exist. The schema and sample catalog are applied when the Go API starts.

If you prefer Docker instead of your local installation, start a separate PostgreSQL instance from the project directory:

```powershell
$env:POSTGRES_DB = "eneba"
$env:POSTGRES_USER = "eneba"
$env:POSTGRES_PASSWORD = "choose-a-local-password"
docker compose up -d postgres
```

Open two terminals from the project directory.

Terminal 1, start the API (PowerShell). Replace `YOUR_PASSWORD` with your local PostgreSQL password; this value is only set in this terminal and is not stored in the repository:

```powershell
cd backend
$env:DATABASE_URL = "postgres://postgres:YOUR_PASSWORD@localhost:5432/eneba?sslmode=disable"
$env:KEY_ENCRYPTION_KEY = "<base64-encoded-32-byte-secret>"
go run .
```

Generate `KEY_ENCRYPTION_KEY` once using a cryptographically secure random generator, encoded as standard Base64 for exactly 32 random bytes. Keep the same value across restarts and deployments; losing or changing it makes encrypted seller inventory and purchased keys unreadable. Set it as a local environment variable and as a secret environment variable on Render. Never commit it or put it in the Dockerfile. Existing plaintext inventory and order keys are encrypted transactionally during API startup before requests are served; startup stops if the secret is missing, malformed, or cannot decrypt existing encrypted keys.

If you started PostgreSQL with Docker Compose, use the same `POSTGRES_USER`, `POSTGRES_PASSWORD`, and `POSTGRES_DB` values from the previous step in `DATABASE_URL` instead of the example `postgres` user.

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
- Save the full AI conversation history, including prompts and responses.
