# migrate

Applies the pending database migrations, for the `migrate` mode of the [server binary](../../../cmd/server/README.md).

```bash
DB_WRITE_DSN="host=localhost user=busypeople password=... dbname=busypeople" ./server migrate
```

The binary embeds the files of [`db/migrations`](../../../db/migrations/README.md), so a server always comes with its own migrations, and an installation without a container needs neither goose nor the source code. Run it before the first `init`, and at each upgrade before the new server starts.

- It only reads the `DB_*` variables, of which it uses `DB_WRITE_DSN`: no settings key, broker or cache.
- It keeps the same record as the goose command (the table `goose_db_version`): both can be used on a database, in any order.
- An advisory lock lets one process migrate at a time. The others wait up to 5 minutes, then find nothing left to do. The goose command doesn't take that lock.
- A migration that fails, or that a signal stops, is rolled back, and the ones before it stay applied: run it again to resume. The exit code is then 1.
- It only goes forward. To roll back, use the goose command (`make db-prev`).

## Tests

`TestUp` and `TestUpFailure` create and drop their own databases on the server of `BP_TEST_DATABASE_URL`, and are skipped without it.
