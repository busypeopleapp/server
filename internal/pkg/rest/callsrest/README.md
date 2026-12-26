# callsrest

What the REST resources serving [calls](../../chats/README.md#calls) share: the chats and [calendars](../resources/calendars/README.md) resources, for members, and the [guest resource](../resources/guest/README.md), for people from outside the workspace.

- `CallOutput` is a call with its participants. A guest among them is `external`, with their `name`. Guests get it without its chat, and with the members' names. The call of a calendar event has no `chat`, but its `event` and, for a series, the original start of its `occurrence`.
- `CallAccessOutput` is what a device needs to take part in one: the call, the SFU and its token, the STUN/TURN servers.

- `CallOutput.bots` are the integrations' [bots](../../chats/README.md#bots-in-calls) invited to the call or in it, never among the participants. `can_invite_bot` and `can_remove_bot` are what the reader may do; absent from live events. `sfu.refuse_audio` tells the SFU takes the [`refuse_audio`](../../../../cmd/sfu/README.md#bots) frame.
- `BotInvitationOutput` is a bot just invited; `ConsentsOutput` and `ConsentOutput` are what someone answered to the bots of their call, and whom these hear.
- `BotError` and `ConsentError` map the errors of the bots, the same everywhere:

| Domain error                                         | REST error                        |
|------------------------------------------------------|-----------------------------------|
| `ErrNotBotManager`                                   | `403` (`NotAllowedToManageBot`)   |
| `ErrNoSuchBot`, `projects.ErrNoSuchProject`          | `404`                             |
| `ErrBotAlreadyInCall`                                | `409` (`BotAlreadyInCall`)        |
| `ErrBotCannotJoinCalls`                              | `409` (`BotCannotJoinCalls`)      |
| `ErrBotNotAllowedInCall`                             | `409` (`BotNotAllowedInThisCall`) |
| `ErrNotInCall` (consents)                            | `409` (`ConsentNotInCall`)        |
| `ErrBotGone`, `ErrCallEnded` for a member (consents) | `410` (`ConsentBotGone`)          |
| `ErrInvalidBotAnswer` (consents)                     | `422` (field error on `answer`)   |

## Dependencies

None: the resources give it what it maps.
