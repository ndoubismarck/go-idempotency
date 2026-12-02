# Releasing

This repo contains five published Go modules (the core, `store/redis`,
`store/postgres`, `adapters/idemgin`, `adapters/idemecho`) and four example
modules under `examples/` (`gin`, `echo`, `redis`, `postgres`). The nested
modules depend on the core module, so the core is always tagged first.

The example modules are never tagged or published. They keep their `replace`
directives permanently, so they always build against this checkout. Skip them
in steps 3 and 4.

## First release (v0.1.0)

Run everything from the repository root unless noted.

### 1. Check main

Make sure CI is green on `main` and that every module's `go.mod` and `go.sum`
are tidy (CI checks this too).

### 2. Tag the core module

```sh
git tag v0.1.0
git push origin v0.1.0
```

Make sure the Go module proxy has it (this also prompts pkg.go.dev to index it):

```sh
GOPROXY=https://proxy.golang.org GOWORK=off go list -m github.com/ndoubismarck/go-idempotency@v0.1.0
```

### 3. Point the nested modules at the tagged core

```sh
for m in store/redis store/postgres adapters/idemgin adapters/idemecho; do
  (cd $m &&
   go mod edit -dropreplace=github.com/ndoubismarck/go-idempotency &&
   go mod edit -require=github.com/ndoubismarck/go-idempotency@v0.1.0 &&
   GOWORK=off go mod tidy)
done
```

Commit ("Use go-idempotency v0.1.0 in nested modules"), push, wait for CI.

For local development from now on, use a workspace instead of `replace`
lines (it's gitignored):

```sh
go work init . ./store/redis ./store/postgres ./adapters/idemgin ./adapters/idemecho \
  ./examples/gin ./examples/echo ./examples/redis ./examples/postgres
```

### 4. Tag the nested modules

Nested module tags are prefixed with the module's directory:

```sh
git tag store/redis/v0.1.0
git tag store/postgres/v0.1.0
git tag adapters/idemgin/v0.1.0
git tag adapters/idemecho/v0.1.0
git push origin --tags
```

Then fetch each through the proxy so pkg.go.dev picks them up:

```sh
for m in store/redis store/postgres adapters/idemgin adapters/idemecho; do
  GOPROXY=https://proxy.golang.org GOWORK=off go list -m github.com/ndoubismarck/go-idempotency/$m@v0.1.0
done
```

### 5. Publish

- In `CHANGELOG.md`, replace `Unreleased` with today's date and commit.
- Create a GitHub release from the `v0.1.0` tag and paste the changelog entry.

## Later releases

- **Core changed:** tag the core first (for example `v0.2.0`). If a nested
  module needs the new core, bump its require with
  `go mod edit -require=github.com/ndoubismarck/go-idempotency@v0.2.0`,
  run `GOWORK=off go mod tidy`, commit, then tag that module.
- **Only a nested module changed:** tag just that module, for example
  `store/redis/v0.1.1`.
- Tags are permanent on the Go proxy. Never move or delete a pushed tag;
  release a new patch version instead.
- Stay on `v0.x` until the API has settled. `v1.0.0` is a promise not to make
  breaking changes.
