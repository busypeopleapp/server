package resterrors_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/testhelpers"
)

func Test_New(t *testing.T) {
	t.Run("without details", func(t *testing.T) {
		err := resterrors.NewBadRequest()

		assert.Equal(t, resterrors.BadRequest, err.Type)
		assert.NotEmpty(t, err.Message)
		assert.Empty(t, err.Details)
		assert.Nil(t, err.Fields)
	})

	t.Run("with details", func(t *testing.T) {
		err := resterrors.NewInvalidRequest("detail one", "detail two")

		assert.Equal(t, resterrors.InvalidRequest, err.Type)
		assert.Len(t, err.Details, 2)
		assert.Equal(t, "detail one", err.Details[0])
		assert.Equal(t, "detail two", err.Details[1])
	})
}

func Test_Error_Error(t *testing.T) {
	err := resterrors.NewNotFound()

	assert.Equal(t, err.Message, err.Error())
}

func Test_Error_FieldError(t *testing.T) {
	t.Run("initializes map on first call", func(t *testing.T) {
		err := resterrors.NewInvalidRequest()
		require.Nil(t, err.Fields)

		err.FieldError("email", "is required")

		require.NotNil(t, err.Fields)
		assert.Equal(t, []string{"is required"}, err.Fields["email"])
	})

	t.Run("appends to existing field", func(t *testing.T) {
		err := resterrors.NewInvalidRequest()

		err.FieldError("email", "is required")
		err.FieldError("email", "must be valid")

		assert.Equal(t, []string{"is required", "must be valid"}, err.Fields["email"])
	})

	t.Run("multiple fields", func(t *testing.T) {
		err := resterrors.NewInvalidRequest()

		err.FieldError("email", "is required")
		err.FieldError("name", "too short")

		assert.Len(t, err.Fields, 2)
		assert.Equal(t, []string{"is required"}, err.Fields["email"])
		assert.Equal(t, []string{"too short"}, err.Fields["name"])
	})
}

func Test_Error_Send(t *testing.T) {
	t.Run("writes status code and JSON body", func(t *testing.T) {
		err := resterrors.NewNotFound("no such item")
		err.FieldError("id", "not found")

		w := httptest.NewRecorder()
		labels := map[string]string{"type": "NotFound"}
		sent := testhelpers.MetricValue(t, "bp_rest_errors_total", labels)
		require.NoError(t, err.Send(t.Context(), w))
		assert.InDelta(t, sent+1, testhelpers.MetricValue(t, "bp_rest_errors_total", labels), 0)

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Contains(t, w.Header().Get("Content-Type"), "application/json")

		var body resterrors.Error
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Equal(t, resterrors.NotFound, body.Type)
		assert.Equal(t, []string{"no such item"}, body.Details)
		assert.Equal(t, []string{"not found"}, body.Fields["id"])
	})

	t.Run("writes the structured data", func(t *testing.T) {
		w := httptest.NewRecorder()
		require.NoError(t, resterrors.NewMfaInvalid().WithAttemptsLeft(2).Send(t.Context(), w))
		var body resterrors.Error
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.NotNil(t, body.Data)
		assert.Equal(t, new(2), body.Data.AttemptsLeft)

		w = httptest.NewRecorder()
		require.NoError(t, resterrors.NewSignInMethodRevoked().WithMethod("google").Send(t.Context(), w))
		body = resterrors.Error{}
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.NotNil(t, body.Data)
		assert.Equal(t, new("google"), body.Data.Method)
	})

	t.Run("does not mutate original fields", func(t *testing.T) {
		err := resterrors.NewBadRequest()
		err.FieldError("x", "bad")

		w := httptest.NewRecorder()
		require.NoError(t, err.Send(t.Context(), w))

		assert.Equal(t, []string{"bad"}, err.Fields["x"])
	})
}

func Test_NewFromValidateInput(t *testing.T) {
	type input struct {
		Email    string `json:"email"    validate:"required,email"`
		Name     string `json:"name"     validate:"required,min=2,max=50"`
		Age      int    `json:"age"      validate:"min=1,max=150"`
		Role     string `json:"role"     validate:"oneof=admin user guest"`
		Password string `json:"password" validate:"required,min=8"`
	}

	t.Run("required fields", func(t *testing.T) {
		err := rest.Validator.Struct(&input{})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["email"])
		assert.NotEmpty(t, restErr.Fields["name"])
		assert.NotEmpty(t, restErr.Fields["password"])
	})

	t.Run("email validation", func(t *testing.T) {
		err := rest.Validator.Struct(&input{
			Email:    "not-an-email",
			Name:     "Jo",
			Age:      25,
			Role:     "admin",
			Password: "12345678",
		})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["email"])
	})

	t.Run("min string length", func(t *testing.T) {
		err := rest.Validator.Struct(&input{
			Email:    "a@b.com",
			Name:     "J",
			Age:      25,
			Role:     "admin",
			Password: "12345678",
		})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["name"])
	})

	t.Run("max string length", func(t *testing.T) {
		var longName strings.Builder
		for range 51 {
			longName.WriteString("a")
		}

		err := rest.Validator.Struct(&input{
			Email:    "a@b.com",
			Name:     longName.String(),
			Age:      25,
			Role:     "admin",
			Password: "12345678",
		})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["name"])
	})

	t.Run("min int value", func(t *testing.T) {
		err := rest.Validator.Struct(&input{
			Email:    "a@b.com",
			Name:     "Jo",
			Age:      0,
			Role:     "admin",
			Password: "12345678",
		})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["age"])
	})

	t.Run("max int value", func(t *testing.T) {
		err := rest.Validator.Struct(&input{
			Email:    "a@b.com",
			Name:     "Jo",
			Age:      200,
			Role:     "admin",
			Password: "12345678",
		})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["age"])
	})

	t.Run("oneof validation", func(t *testing.T) {
		err := rest.Validator.Struct(&input{
			Email:    "a@b.com",
			Name:     "Jo",
			Age:      25,
			Role:     "superadmin",
			Password: "12345678",
		})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		assert.NotEmpty(t, restErr.Fields["role"])
	})

	t.Run("uses json field names", func(t *testing.T) {
		err := rest.Validator.Struct(&input{})
		require.Error(t, err)

		restErr := resterrors.NewFromValidateInput(t.Context(), err)

		require.NotNil(t, restErr.Fields)
		// Must use json tag names, not Go struct field names.
		assert.Contains(t, restErr.Fields, "email")
		assert.Contains(t, restErr.Fields, "name")
		assert.Contains(t, restErr.Fields, "password")
		assert.NotContains(t, restErr.Fields, "Email")
		assert.NotContains(t, restErr.Fields, "Name")
		assert.NotContains(t, restErr.Fields, "Password")
	})

	t.Run("non-validator error", func(t *testing.T) {
		restErr := resterrors.NewFromValidateInput(t.Context(), assert.AnError)

		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Nil(t, restErr.Fields)
	})
}
