# Development

[← Installation and operation](getting-started.md)

For those who work on the Matchmaking Server code. The mandatory rules are in [AGENTS.md](../AGENTS.md).

## Unit tests

No services are needed:

```sh
go vet ./...
go test ./...
```

Admin page:

```sh
cd internal/admin/web
npm ci
node --test "tests/*.mjs"
npm run build
```

## Integration tests

These need PostgreSQL, Redis and Open Match 2. **Use disposable containers only**: the tests write to the database and to Redis.

1. Start the containers. The ports are examples; choose free ones.

   ```sh
   docker network create mm-test
   docker run -d --rm --name mm-test-pg --network mm-test -p 127.0.0.1:15432:5432 -e POSTGRES_PASSWORD=test -e POSTGRES_DB=mm postgres:16.16-alpine
   docker run -d --rm --name mm-test-redis --network mm-test -p 127.0.0.1:16379:6379 redis:7.4.12-alpine
   docker run -d --rm --name mm-test-om --network mm-test -p 127.0.0.1:15581:50581 -e OM_GRPC_PORT=50581 -e OM_REDIS_WRITE_HOST=mm-test-redis -e OM_REDIS_WRITE_PORT=6379 -e OM_REDIS_WRITE_USER=default -e OM_REDIS_WRITE_PASSWORD=test -e OM_REDIS_READ_HOST=mm-test-redis -e OM_REDIS_READ_PORT=6379 -e OM_REDIS_READ_USER=default -e OM_REDIS_READ_PASSWORD=test -e OM_OTEL_SIDECAR=false -e OM_CACHE_TICKET_TTL_MS=3600000 us-docker.pkg.dev/open-match-public-images/open-match2/om-core@sha256:57003077dae638801826138332f5793364fe13995de78b4475c8951e17e37e54
   ```

2. Set the variables:

   ```sh
   export DATABASE_URL="postgres://postgres:test@127.0.0.1:15432/mm?sslmode=disable"
   export MM_TEST_POSTGRES_URL="$DATABASE_URL"
   export REDIS_ADDR=127.0.0.1:16379 MM_TEST_REDIS_ADDR=127.0.0.1:16379
   export MM_TEST_OM_ADDR=127.0.0.1:15581
   export REDIS_PASSWORD=test ADMIN_INIT_PASSWORD=test-password AUTH_MODE=disabled
   ```

   In PowerShell, use `$env:NAME = "value"` for each one.

3. Run the `admin` tests first: they create the schema that the others use.

   ```sh
   go test -tags integration -count=1 -v ./internal/admin
   go test -tags integration -count=1 -v ./internal/director ./internal/frontend ./internal/storage/redisstore
   ```

   Look for `SKIP` in the output: some tests skip themselves when a variable is missing.

4. Remove the containers:

   ```sh
   docker stop mm-test-om mm-test-redis mm-test-pg
   docker network rm mm-test
   ```

## Database schema

Until the first stable version, `1.1.0`, change [`migrations/001_init.sql`](../migrations/001_init.sql) directly and note it in the [changelog](../CHANGELOG.md). From `1.1.0` on, add the next numbered file instead and never edit an old one.
