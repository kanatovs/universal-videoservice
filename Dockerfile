# One image with the server, the admin command, migrations and the built web client.
FROM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ENV CGO_ENABLED=0 GOBIN=/out
WORKDIR /src
# The same migration tool and version as in the development guide.
RUN go install -trimpath -ldflags='-s -w' \
    -tags 'no_clickhouse no_libsql no_mysql no_mssql no_sqlite3 no_vertica no_ydb' \
    github.com/pressly/goose/v3/cmd/goose@v3.30.2
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN go install -trimpath -ldflags='-s -w' ./cmd/server ./cmd/admin

FROM alpine:3@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
COPY --from=build /out/ /usr/local/bin/
COPY migrations /app/migrations
COPY --from=web /src/web/dist /app/web
ENV HTTP_ADDR=0.0.0.0:8080 WEB_DIR=/app/web
USER 65532:65532
EXPOSE 8080
CMD ["server"]
