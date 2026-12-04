FROM rust:1-alpine AS build
RUN apk add --no-cache musl-dev
WORKDIR /src
COPY Cargo.toml Cargo.lock build.rs ./
COPY src ./src
COPY sql/migrations ./sql/migrations
RUN cargo build --locked --release --bins

FROM rust:1-alpine AS bot
COPY --from=build /src/target/release/bot /usr/local/bin/bot
USER nobody
ENTRYPOINT ["bot"]

FROM rust:1-alpine AS updater
COPY --from=build /src/target/release/updater /usr/local/bin/updater
USER nobody
ENTRYPOINT ["updater"]
