# Eneba Marketplace

A small React + TypeScript frontend and Go REST API for the internship assignment.

## Requirements

- Node.js 20.19+ or 22.12+
- pnpm 9 or newer
- Go 1.22 or newer

## Run locally

Open two terminals from this directory.

Terminal 1, start the API:

```sh
cd backend
go run .
```

Terminal 2, install frontend dependencies once and start Vite:

```sh
cd frontend
pnpm install
pnpm dev
```

Open the local URL printed by Vite. Its `/api` requests are proxied to the Go server on port 8080.

## Current scope

- React + TypeScript app shell
- Go API with health, product list, product detail, search, and simulated checkout endpoints
- Vite development proxy between the frontend and API
- Store page with platform and region filters plus price sorting
- Product detail route for every sample product, with placeholder seller offers
- Search by product name, category, or platform, including a small typo tolerance
- Local browser cart with offer removal and server-validated demo checkout

Products and sellers are sample data held in the Go API. Checkout asks for an email but does not process a payment. It returns generated demo keys that are not redeemable and does not persist orders. Database storage, authentication, payment processing, and real key delivery are not implemented yet.

## Before submission

- Publish this repository and provide its GitHub URL.
- Deploy the app and provide its public URL.
- Save the full AI conversation history, including prompts and responses.
