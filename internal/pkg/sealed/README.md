# sealed

Encrypts the secrets the server stores in the database and must read back: TOTP secrets ([mfa](../mfa/README.md)), the configuration of the workspaces' identity providers and their refresh tokens ([connections](../connections/README.md), [signin](../signin/README.md)).

## Overview

Secrets are encrypted with AES-GCM under the instance's sensitive key (`settings.SensitiveKey`, 32 bytes), as sensitive settings are. A sealed value is `base64(nonce || ciphertext || tag)`, with a random 12-byte nonce for each value.

| Function | Description                                                         |
|----------|---------------------------------------------------------------------|
| `Seal`   | Encrypts a secret                                                   |
| `Open`   | Decrypts a sealed value (`ErrCiphertext` for one that is not valid) |

Changing the sensitive key makes every sealed value unreadable: the TOTP factors, the identity providers and their sessions' refresh tokens must then be set up again.

## Dependencies

None: callers pass the key.
