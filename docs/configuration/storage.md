# PostgreSQL and Redis data

[← Configuration](../configuration.md)

## PostgreSQL

PostgreSQL holds durable data. The schema is created by [`migrations/001_init.sql`](../../migrations/001_init.sql). `admin` runs migrations on start when `DB_MIGRATE_ON_START=true`, which is the default and set by Docker Compose.

During the beta, schema changes are made in `001_init.sql` itself. An existing database has already applied `001_init`, so it does not receive them: recreate it when the [changelog](../../CHANGELOG.md) says so. See [Upgrade](../getting-started/operations.md#upgrade).

| Table | Content |
|---|---|
| `schema_migrations` | Applied migrations |
| `admin_users` | Admin accounts: username, display name, email, Argon2id password hash, root or admin role, status `pending`, `active` or `disabled`, `can_read` and `can_write` |
| `games` | `game_id`, `game_code`, name, description, `enabled` or `disabled`, mode configuration in `modes_json` |
| `registration_keys` | Per game: name, restricted region, SHA-256 hash of the key, prefix and last 4 characters, auto-approve, revocation time. The key itself is not stored |
| `game_servers` | `server_id`, game, region, `is_approved`, `health_url`, `accept_url`, `drain_url`, `resume_url`, `config_url`, `start_url`, `stop_url`, `reset_url` (optional), `is_online`, `unresponsive`, `unresponsive_since` (NULL when the flag is off), `admission_paused`, metadata |
| `audit_logs` | Actor, action, target, change, IP and time |

Deleting a game deletes its Registration Keys and servers.

PostgreSQL data is in the `postgres_data` volume. `docker compose down -v` deletes it.

## Redis

Redis holds temporary state:

- Open Match 2 tickets and waiting ticket state.
- Game and game server configuration cache, synchronised from PostgreSQL.
- Locks limiting each player to one ticket per game.
- Admin sessions, failed sign-in and rate limit counters.
- Game server cooldown and latest health result.
- Pub/Sub channels for configuration changes and match results.
- Number of matches created.

Application keys use the `mm:` prefix. Open Match 2 uses its own keys in the same Redis. Never run `FLUSHDB` or `FLUSHALL` on it.

Redis data is in the `redis_store` volume with AOF enabled.
