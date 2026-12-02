MODULES := . store/redis store/postgres adapters/idemgin adapters/idemecho examples/gin examples/echo examples/redis examples/postgres

.PHONY: test vet fmt work services-up services-down

# The Redis and Postgres tests are skipped unless REDIS_URL and POSTGRES_URL
# are set. `make services-up` starts both on their default ports; then:
#   REDIS_URL=redis://localhost:6379/0 \
#   POSTGRES_URL='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable' \
#   make test

test: work
	@for m in $(MODULES); do echo "== $$m"; (cd $$m && go test -race -count=1 ./...) || exit 1; done

vet: work
	@for m in $(MODULES); do (cd $$m && go vet ./...) || exit 1; done

fmt:
	gofmt -l -w .

# Local workspace so the nested modules use this checkout of the core module.
work:
	@test -f go.work || go work init $(MODULES)

services-up:
	docker run -d --rm --name idem-redis -p 6379:6379 redis:7
	docker run -d --rm --name idem-pg -p 5432:5432 -e POSTGRES_PASSWORD=postgres postgres:16

services-down:
	-docker stop idem-redis idem-pg
