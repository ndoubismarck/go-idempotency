# Contributing

Thanks for helping. Bug reports, docs fixes and pull requests are all welcome.

## Repository layout

This repo holds several Go modules, each with its own `go.mod`:

| Module | Path |
|---|---|
| Core, memory store, conformance suite | `.` |
| Redis store | `store/redis` |
| PostgreSQL store | `store/postgres` |
| Gin adapter | `adapters/idemgin` |
| Echo adapter | `adapters/idemecho` |

Run commands inside the module you're changing.

## Running tests

Core module (no services needed):

```sh
go test -race ./...
```

Redis and PostgreSQL stores need running servers. Their tests are skipped unless these variables are set:

```sh
docker run -d --name idem-redis -p 6379:6379 redis:7
docker run -d --name idem-pg -p 5432:5432 -e POSTGRES_PASSWORD=postgres postgres:16

export REDIS_URL=redis://localhost:6379/0
export POSTGRES_URL='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable'

(cd store/redis && go test -race ./...)
(cd store/postgres && go test -race ./...)
```

To test the stores and adapters against your local changes to the core module, create a workspace (it's gitignored):

```sh
go work init . ./store/redis ./store/postgres ./adapters/idemgin ./adapters/idemecho
```

`make test`, `make vet` and `make fmt` run across all the modules, and `make services-up` starts the Redis and Postgres containers from above.

## Pull requests

- Run `gofmt`, `go vet ./...` and the tests for every module you touched.
- Run `go mod tidy` (with `GOWORK=off`) if you changed dependencies.
- New store behavior belongs in the `storetest` conformance suite so every store is held to it.
- Keep the core module free of third-party dependencies.
- Add a line to `CHANGELOG.md` under an `Unreleased` heading.
