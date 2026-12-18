# slicesteroid

Generic slice utilities.

## Functions

| Function                                              | Description                                                                                                                              |
|-------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------|
| `Map[T, U](s []T, f func(T) U) []U`                   | Returns a new slice with `f` applied to each element of `s`.                                                                             |
| `Reduce[T, U](s []T, initial U, f func(U, T) U) U`    | Reduces a slice to a single value by applying `f` with an accumulator.                                                                   |
| `Intersection[T comparable](a, b []T) []T`            | Returns elements present in both `a` and `b`, in the order of their first appearance in `a`, de-duped. Returns nil when either is empty. |
| `CSV[T fmt.Stringer](s []T) string`                   | Joins each element's `String()` representation with `", "`. Returns `""` for empty/nil input.                                            |

## Usage

```go
names := slicesteroid.Map(users, func(u User) string {
    return u.Name
})

total := slicesteroid.Reduce(orders, 0, func(acc int, o Order) int {
    return acc + o.Amount
})

dup := slicesteroid.Intersection(admins, members)  // []types.IDV7
detail := slicesteroid.CSV(dup)                    // "id-1, id-2"
```
