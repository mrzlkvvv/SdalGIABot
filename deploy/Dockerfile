FROM golang:1-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN go build -trimpath -tags timetzdata -ldflags="-s -w" -o /out/ ./cmd/bot ./cmd/updater

FROM scratch AS runtime
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /src/sql/migrations /sql/migrations
USER 65534:65534

FROM runtime AS bot
COPY --from=build /out/bot /bot
ENTRYPOINT ["/bot"]

FROM runtime AS updater
COPY --from=build /out/updater /updater
ENTRYPOINT ["/updater"]
