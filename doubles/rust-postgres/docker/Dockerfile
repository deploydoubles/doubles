# syntax=docker/dockerfile:1
# Monorepo: APP_DIR=doubles/rust-postgres. Split repo: APP_DIR=. (the default).
ARG RUST_VERSION=1.94
FROM rust:${RUST_VERSION}-bookworm AS build
WORKDIR /src
ARG APP_DIR=.
COPY ${APP_DIR}/Cargo.toml ${APP_DIR}/Cargo.lock ./
COPY ${APP_DIR}/src ./src
COPY ${APP_DIR}/migrations ./migrations
RUN cargo build --release --locked --bins
COPY ${APP_DIR}/deploy-report.config.json ./
ARG REVISION=
RUN printf '%s\n' "$REVISION" > REVISION

FROM debian:bookworm-slim AS app
RUN apt-get update && apt-get install -y --no-install-recommends libssl3 ca-certificates curl \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system double && useradd --system --gid double double
WORKDIR /app
COPY --from=build /src/target/release/rust-postgres /src/target/release/worker /src/target/release/migrate ./target/release/
COPY --from=build /src/REVISION /src/deploy-report.config.json ./
RUN mkdir storage && chown double:double storage
USER double
ENV APP_ENV=production PORT=8080
EXPOSE 8080
CMD ["target/release/rust-postgres"]
