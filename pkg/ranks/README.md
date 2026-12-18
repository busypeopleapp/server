# ranks

Fractional ranks to order siblings: strings compared byte by byte, so that a rank can always be made between two others without renumbering anything.

## Usage

| Function                 | Description                                                                                  |
|--------------------------|----------------------------------------------------------------------------------------------|
| `Between(before, after)` | A rank strictly between two ranks; an empty `before` means first, an empty `after` means last |
| `After(before)`          | A rank after `before` (empty: the first rank)                                                 |

Ranks use the digits `0-9A-Za-z`, in byte order, and never end with `0`, so that a rank can always be made before any of them. Compare them byte by byte: in SQL, with `COLLATE "C"`. `ErrInvalid` is returned for a rank with another character, ending with `0`, or when `before` is not lower than `after`.

The [documents](../../internal/pkg/documents/README.md) tree orders folders and pages with them.
