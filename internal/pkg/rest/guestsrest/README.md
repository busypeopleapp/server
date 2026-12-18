# guestsrest

What the REST resources inviting people from outside the workspace share (see [guests](../../guests/README.md)): the calendars, chats, documents and guests resources.

- `Error` maps the errors of invitations to REST errors, each address refused being an error of the field given; nil for any other error.
- `InvitationOutput` is an invitation.

| Domain error                                                                  | REST                                              |
|-------------------------------------------------------------------------------|---------------------------------------------------|
| `ErrNoMailing`                                                                | `501` (`NoMailing`)                               |
| `ErrUnavailable`                                                              | `403` (`GuestAccessDisabled`)                     |
| `LimitError`                                                                  | `429` (`GuestLimitMember`, `GuestLimitWorkspace`) |
| `ErrInvalidInvites`, `ErrTooManyCallGuests`, `AddressesError`, `MembersError` | `422` (field errors)                              |

## Dependencies

None: the resources give it what it maps.
