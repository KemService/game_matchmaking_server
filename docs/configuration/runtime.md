# Runtime configuration updates

[← Configuration](../configuration.md)

## Hot reload

When an Admin creates, edits or deletes a game, or the server list changes, `admin` saves to PostgreSQL, updates the Redis cache and publishes a change notification.

`frontend`, `mmf` and `director` receive it and update their in-memory cache. They also reload the whole cache from Redis every `CONFIG_RESYNC_INTERVAL_SEC` seconds, to recover from a missed notification.

PostgreSQL is the source of truth. If the Redis cache is lost, services rebuild it from PostgreSQL.

Server changes from registration, deregistration or being marked `unresponsive` are synchronised the same way.

### Server online and offline state

The initial schema applies to new databases.
