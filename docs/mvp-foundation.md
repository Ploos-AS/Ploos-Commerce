# MVP foundation

Requires Go 1.23 or newer; use a maintained Go release for development. No external dependencies.

```sh
go test ./...
go vet ./...
go run ./cmd/ploos-commerce version
go run ./cmd/ploos-commerce help
go build -trimpath -o /tmp/ploos-commerce ./cmd/ploos-commerce
```

CLI is local only; no network or provider mutations. Version is a development placeholder, not a release. Versioned catalogue schemas and synthetic fixtures are deferred to the next implementation slices. CI is the next PR.
