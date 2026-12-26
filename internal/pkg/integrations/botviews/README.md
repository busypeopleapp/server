# integrations/botviews

Reads pages and calendar events as an integration's bot sees them, for the [integrations](../README.md)' events: it provides their `Pages` and `CalendarEvents`. A separate package keeps `integrations` from importing [documents](../../documents/README.md) and [calendars](../../calendars/README.md), which register their settings and plan features when imported: the REST authentication imports `integrations`, so every package importing the REST server (tests included) would register them too.

The views read in the handler's transaction, on the primary, never on the read replica: a page or an event just made is seen.

| Method        | Reads                                                   | Not seen (`false`, no error)                                          |
|---------------|---------------------------------------------------------|-----------------------------------------------------------------------|
| `PageForBot`  | `AccessDocumentInTx`, at `LevelView`, the bot as viewer | Hidden, forbidden, or pages off in the workspace                      |
| `EventForBot` | `EventInTx`, the bot as actor                           | No such event or calendar, calendars off, or a private event (masked) |

`SyncFolder` keeps the folder of an integration in `/integrations` (`SyncIntegrationFolder`), in the transaction of the change of the integration.

The views answer the objects of the events (`integrations.PageObject`, `integrations.CalendarEventObject`), documented in the [integrations README](../README.md#payload).

## Dependencies

| Dependency                               | Description                                                               |
|------------------------------------------|---------------------------------------------------------------------------|
| [`Documents`](../../documents/README.md) | `AccessDocumentInTx`: a page as a viewer sees it; `SyncIntegrationFolder` |
| [`Calendars`](../../calendars/README.md) | `EventInTx`: a calendar event as an actor sees it                         |
