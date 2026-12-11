# Working agreements

- Communicate with the user and write code comments in Russian. Write documentation in English, except for [the product specification](docs/SPEC.md), which is in Russian.
- Discuss architectural decisions, new dependencies, and the choice of libraries, container images, and their versions with the user before implementation.
- Propose UI changes and wait for the user's confirmation before implementing them.
- Follow the [implementation guide](docs/IMPLEMENTATION.md). Keep exam rules in `internal/domain`, use cases and their interfaces in `internal/app`, and platform-specific code in adapters.
- Format changed Go files with `gofmt`. Run `golangci-lint run ./...`, `go test ./...`, and `go vet ./...`. For migration changes, verify up/down/up on `postgres:18-alpine` using `sh scripts/check-migrations.sh`.
- Make a Conventional Commit after each complete logical change.
