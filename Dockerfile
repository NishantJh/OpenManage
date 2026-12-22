FROM node:26-alpine@sha256:6bd9ab43c0ec0190ca7b2d193906cb8b7edf6e7f4afa43ddeccd6452710bffb5 AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
RUN mkdir -p cmd/openmanage/web/dist
COPY --from=frontend /src/web/dist/ ./cmd/openmanage/web/dist/
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/openmanage ./cmd/openmanage

FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
# Pin the app user to UID 100 / GID 101 before upgrading packages. An upgraded package can add
# a system user and shift the next free UID, which makes an existing /data volume (and its
# encryption.key) unreadable to the new image.
RUN addgroup -S -g 101 openmanage && adduser -S -u 100 -G openmanage openmanage \
 && apk upgrade --no-cache && apk add --no-cache ca-certificates tzdata \
 && install -d -o openmanage -g openmanage -m 700 /data
WORKDIR /app
COPY --from=backend /out/openmanage /app/openmanage
USER openmanage
EXPOSE 8080
ENV LISTEN_ADDR=:8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 CMD ["/app/openmanage", "healthcheck"]
ENTRYPOINT ["/app/openmanage"]
