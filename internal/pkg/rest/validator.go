package rest

import (
	"reflect"

	"github.com/go-playground/validator/v10"

	"busypeople.tech/server/pkg/types"
)

// Validator is the shared struct validator used to validate route inputs and outputs.
var Validator = newValidator()

// newValidator is the validator of route inputs and outputs: a
// [types.Patch] field is validated by its value when one is set, and
// skipped when left out or null (its tags start with `omitempty`).
func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterCustomTypeFunc(patchedString, types.Patch[string]{})
	return v
}

// patchedString is the value a string patch validates as: the string
// set, else nothing. The validator hands fields over as reflect values.
func patchedString(field reflect.Value) any {
	p, ok := reflect.TypeAssert[types.Patch[string]](field)
	if !ok || p.Value == nil {
		return nil
	}
	return *p.Value
}
