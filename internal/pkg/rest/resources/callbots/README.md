# resources/callbots

REST endpoints for the bots of integrations that take part in calls: what a call is about, and how to join it.

## Overview

The rules are in the [chats](../../../chats/README.md#bots-in-calls) package. The routes are for the bot itself, with an [integration token](../../../integrations/README.md#api-calls) holding `calls:read`. People invite bots and answer them with the routes of [chats](../chats/README.md), [events](../calendars/README.md) and [guests](../guest/README.md).

1. `call.invited` tells the integration a bot is invited, with the same fields as `GET /calls/bots/{bot}`: `{bot}` is its `id`, the bot's presence in the call. A bot that starts reads `GET /calls/bots`, in case it missed one.
2. `POST /calls/bots/{bot}/join`, within 1 minute, gives why it joins and its privacy terms, and returns the media server's address and token.
   Or `POST /calls/bots/{bot}/refuse`, before joining, so that nobody is asked for their audio.
3. It connects to the [SFU](../../../../../cmd/sfu/README.md#bots), and gets the audio of the people who accept. `call.consent_changed` tells it each answer.
4. It joins again before `sfu.expires_at`, or after a lost connection: the answers stay. `call.ended` or `call.bot_removed` tells it the end.

## Endpoints

| Method | Path                       | Auth                                                                  | Status | Description                                                           |
|--------|----------------------------|-----------------------------------------------------------------------|--------|-----------------------------------------------------------------------|
| GET    | `/calls/bots`              | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | The calls the bot is invited to or in now                             |
| GET    | `/calls/bots/{bot}`        | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | What a call is about, who is in it and what they answered             |
| POST   | `/calls/bots/{bot}/join`   | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Join (`device`, `reason`, `privacy_url`), or renew the access to it   |
| POST   | `/calls/bots/{bot}/leave`  | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `204`  | Leave the call; again, nothing changes                                |
| POST   | `/calls/bots/{bot}/refuse` | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `204`  | Refuse the invitation; who invited the bot is told, with its `reason` |

`reason` and `privacy_url` are objects by locale (`{"en_US": "...", "fr_FR": "..."}`), `en_US` required: plain text of up to 500 characters, and https addresses. They may be left out once the bot joined, and never change during the call. The `reason` of a refusal is one too, optional: only who invited the bot sees it, in the notification `call.bot_not_joined`.

## Errors

| Domain error                                                            | REST error                        |
|-------------------------------------------------------------------------|-----------------------------------|
| `ErrDisabled`                                                           | `403`                             |
| `ErrCallQuota`                                                          | `403` (`PlanQuota`)               |
| `ErrNoSuchBot`, `ErrNoSuchCall`, `ErrNoSuchChat`                        | `404`                             |
| `ErrBotNotAllowedInCall` (the channel became private, for example)      | `409` (`BotNotAllowedInThisCall`) |
| `ErrBotTextsChanged`                                                    | `409`                             |
| `ErrBotInvitationExpired`                                               | `410` (`BotInvitationExpired`)    |
| `ErrBotGone`, `ErrCallEnded`                                            | `410`                             |
| `InvalidBotTextsError` (what is wrong in `details`), `ErrInvalidDevice` | `422`                             |
| `ErrNoMediaServer`                                                      | `503` (`NoMediaServer`)           |

## Dependencies

| Dependency                          | Description                                  |
|-------------------------------------|----------------------------------------------|
| [`Chats`](../../../chats/README.md) | The calls, and what a bot is told about them |
