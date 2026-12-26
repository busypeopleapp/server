# roomtoken

What lets a device into a call: the room tokens that the API signs and an SFU checks, and the credentials of the TURN servers.

## Overview

The package reads no setting and no database: the SFU and TURN servers use it with the keys they are given. The keys themselves are managed by [callnodes](../callnodes/README.md).

Tokens and TURN credentials last `TTL` (1 h) for members and `GuestTTL` (10 min) for guests.

## Room tokens

A token is `<claims>.<signature>`, both in base64url without padding: the JSON claims, and the Ed25519 signature of the first part. Only the API holds the private key, so an SFU can check a token but never make one.

`Sign` writes the identifier of its key in the claims (`kid`). `Verify` refuses (`ErrInvalid`) a token that is malformed, signed with a key the SFU does not hold, changed, expired, or meant for another SFU (`node`).

| Claim    | Description                                                                                                 |
|----------|-------------------------------------------------------------------------------------------------------------|
| `node`   | The only SFU that accepts the token                                                                         |
| `kid`    | The key that signed it                                                                                      |
| `ws`     | Workspace of the call                                                                                       |
| `chat`   | Chat of the call; absent for the call of a calendar event                                                   |
| `call`   | The call                                                                                                    |
| `user`   | The user, or the guest                                                                                      |
| `device` | Device of the user                                                                                          |
| `kind`   | Kind of the call                                                                                            |
| `guest`  | The user is a guest, from outside the workspace                                                             |
| `bot`    | Bots only: the presence of the bot in the call. It receives the audio of who accepted it, and sends nothing |
| `iat`    | Guests only: when it was signed (Unix milliseconds), to refuse it once they left                            |
| `max`    | Most people in the room; absent: no limit                                                                   |
| `ends`   | When the room ends (Unix seconds), with the workspace's call hours; absent: never                           |
| `exp`    | When the token expires (Unix seconds)                                                                       |

## TURN credentials

`TURNCredentials` follows the TURN REST scheme that coturn and pion/turn support: the password is the base64 HMAC-SHA1 of the username, under a secret shared with the TURN servers. The username is one of:

| Username                   | Secret                                                             |
|----------------------------|--------------------------------------------------------------------|
| `<expiry>:<user>:<key id>` | A key of the server, which rotates: the username must name it      |
| `<expiry>:<user>`          | The `calls.turn_secret` setting; the form that coturn servers take |

`ParseTURNUsername` reads them back. It proves nothing: the server must check the password, with `TURNCredential`.

## Dependencies

None.
