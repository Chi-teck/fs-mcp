# Development

## Commands

```bash
go build ./...
go vet ./...
go test ./...
gofmt -l .    # must print nothing
```

## Tests against FreeScout

Tests that need a FreeScout instance run only when `FREESCOUT_TEST_URL` and `FREESCOUT_TEST_API_KEY` are set. Some of
them send replies, so use a test instance whose outgoing mail is caught, never production.

## Dependencies

Update only the direct dependencies in `go.mod`: `go get <module>@latest`, then `go mod tidy`. Indirect ones stay at
the versions the modules that need them ask for; `go get -u ./...` would raise those too.

The exception is a vulnerability: when `govulncheck`, which CI runs, reports one in an indirect dependency, raise that
module alone.

Dependabot proposes the direct and GitHub Actions updates monthly.
