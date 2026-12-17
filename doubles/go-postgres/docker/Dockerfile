# syntax=docker/dockerfile:1
# Monorepo: APP_DIR=doubles/go-postgres. Split repo: APP_DIR=. (the default).
# Platforms do not need this file; it deliberately lives below the app root.
ARG GO_VERSION=1.26
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
ARG APP_DIR=.
COPY ${APP_DIR}/go.mod ${APP_DIR}/go.sum ./
RUN go mod download
COPY ${APP_DIR}/ ./
RUN CGO_ENABLED=0 go build -o bin/api ./cmd/api \
    && CGO_ENABLED=0 go build -o bin/worker ./cmd/worker \
    && CGO_ENABLED=0 go build -o bin/migrate ./cmd/migrate
ARG REVISION=
RUN printf '%s\n' "$REVISION" > REVISION

FROM alpine:3.23 AS app
RUN apk add --no-cache ca-certificates \
    && addgroup -S double && adduser -S -G double double
WORKDIR /app
COPY --from=build /src/bin/ ./bin/
COPY --from=build /src/REVISION /src/deploy-report.config.json ./
RUN mkdir storage && chown double:double storage
USER double
ENV APP_ENV=production PORT=8080
EXPOSE 8080
CMD ["bin/api"]
