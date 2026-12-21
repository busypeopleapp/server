package appversions

import "busypeople.tech/server/internal/pkg/auth"

// Floors are the oldest versions of each app the server still works with:
// raise an app's floor when a change of the API breaks its older versions.
// The minimum in force is the higher of the floor and the instance's
// setting. A kind without a floor has none; each floor is a version as
// the settings take it (1.2.3).
//
//nolint:gochecknoglobals,exhaustive // The code's floors, read by the module; a kind without one is left out.
var Floors = map[auth.ClientKind]string{}
