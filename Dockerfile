FROM node:22-bookworm-slim AS frontend-build

WORKDIR /app/frontend
RUN corepack enable && corepack prepare pnpm@9.15.9 --activate
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm build

FROM golang:1.27.5-alpine AS backend-build

WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/eneba-server .

FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app
COPY --from=backend-build --chown=nonroot:nonroot /out/eneba-server /app/eneba-server
COPY --from=frontend-build --chown=nonroot:nonroot /app/frontend/dist /app/frontend/dist

ENV FRONTEND_DIST_DIR=/app/frontend/dist
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/eneba-server"]
