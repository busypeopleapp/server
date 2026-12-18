# callsrest

What the REST resources serving [calls](../../chats/README.md#calls) share: the chats and [calendars](../resources/calendars/README.md) resources, for members, and the [guest resource](../resources/guest/README.md), for people from outside the workspace.

- `CallOutput` is a call with its participants. A guest among them is `external`, with their `name`. Guests get it without its chat, and with the members' names. The call of a calendar event has no `chat`, but its `event` and, for a series, the original start of its `occurrence`.
- `CallAccessOutput` is what a device needs to take part in one: the call, the SFU and its token, the STUN/TURN servers.

## Dependencies

None: the resources give it what it maps.
