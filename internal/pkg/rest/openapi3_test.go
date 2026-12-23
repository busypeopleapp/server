package rest_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	yaml "github.com/pb33f/go-yaml"
	libopenapi "github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

func Test_Server_Openapi3Schema(t *testing.T) {
	s := &rest.Server{}

	t.Run("struct generates object schema with properties", func(t *testing.T) {
		type Inner struct {
			Name  string `json:"name"  description:"The name"  validate:"required"`
			Count int    `json:"count" description:"The count"`
		}

		v := reflect.ValueOf(Inner{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"object"}, schema.Type)

		nameProxy, ok := schema.Properties.Get("name")
		require.True(t, ok)
		nameSchema, err := nameProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, nameSchema.Type)
		assert.Equal(t, "The name", nameSchema.Description)

		countProxy, ok := schema.Properties.Get("count")
		require.True(t, ok)
		countSchema, err := countProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"integer"}, countSchema.Type)

		assert.Contains(t, schema.Required, "name")
	})

	t.Run("struct skips fields without json tag", func(t *testing.T) {
		type Tagged struct {
			Visible string `json:"visible"`
			Hidden  string
		}

		v := reflect.ValueOf(Tagged{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, 1, schema.Properties.Len())

		_, ok := schema.Properties.Get("visible")
		assert.True(t, ok)
	})

	t.Run("nested struct", func(t *testing.T) {
		type Child struct {
			Value string `json:"value" description:"Child value"`
		}
		type Parent struct {
			Child Child `json:"child" description:"A child"`
		}

		v := reflect.ValueOf(Parent{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"object"}, schema.Type)

		childProxy, ok := schema.Properties.Get("child")
		require.True(t, ok)
		childSchema, err := childProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"object"}, childSchema.Type)

		valProxy, ok := childSchema.Properties.Get("value")
		require.True(t, ok)
		valSchema, err := valProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, valSchema.Type)
		assert.Equal(t, "Child value", valSchema.Description)
	})

	t.Run("map of string to slice of strings", func(t *testing.T) {
		type Form struct {
			Fields map[string][]string `json:"fields" description:"Field errors"`
		}

		v := reflect.ValueOf(Form{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)

		fieldsProxy, ok := schema.Properties.Get("fields")
		require.True(t, ok)
		fieldsSchema, err := fieldsProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"object"}, fieldsSchema.Type)
		require.NotNil(t, fieldsSchema.AdditionalProperties)

		valSchema, err := fieldsSchema.AdditionalProperties.A.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"array"}, valSchema.Type)
		require.NotNil(t, valSchema.Items)

		elemSchema, err := valSchema.Items.A.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, elemSchema.Type)
	})

	t.Run("map with non-string key is rejected", func(t *testing.T) {
		v := reflect.ValueOf(map[int]string{})
		_, _, _, err := s.Openapi3Schema(v, "")

		require.Error(t, err)
		require.ErrorContains(t, err, "unsupported map key type")
	})

	t.Run("map of string to string", func(t *testing.T) {
		type Meta struct {
			Labels map[string]string `json:"labels" description:"Key-value labels"`
		}

		v := reflect.ValueOf(Meta{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)

		labelsProxy, ok := schema.Properties.Get("labels")
		require.True(t, ok)
		labelsSchema, err := labelsProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"object"}, labelsSchema.Type)
		require.NotNil(t, labelsSchema.AdditionalProperties)

		valSchema, err := labelsSchema.AdditionalProperties.A.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, valSchema.Type)
	})

	t.Run("slice of pointer to struct", func(t *testing.T) {
		type Item struct {
			ID string `json:"id" description:"Item ID"`
		}
		type List struct {
			Items []*Item `json:"items" description:"List of items"`
		}

		v := reflect.ValueOf(List{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)

		itemsProxy, ok := schema.Properties.Get("items")
		require.True(t, ok)
		itemsSchema, err := itemsProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"array"}, itemsSchema.Type)
		require.NotNil(t, itemsSchema.Items)

		elemSchema, err := itemsSchema.Items.A.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"object"}, elemSchema.Type)

		idProxy, ok := elemSchema.Properties.Get("id")
		require.True(t, ok)
		idSchema, err := idProxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, idSchema.Type)
	})

	t.Run("bool field", func(t *testing.T) {
		v := reflect.ValueOf(true)
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"boolean"}, schema.Type)
	})

	t.Run("uint types", func(t *testing.T) {
		v := reflect.ValueOf(uint32(42))
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"integer"}, schema.Type)
		assert.Equal(t, "int64", schema.Format)
		require.NotNil(t, schema.Minimum)
		assert.InDelta(t, float64(0), *schema.Minimum, 0)
	})

	t.Run("uint64 has a minimum and no maximum", func(t *testing.T) {
		schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(uint64(1)), "")

		require.NoError(t, err)
		require.NotNil(t, schema.Minimum)
		assert.InDelta(t, float64(0), *schema.Minimum, 0)
		assert.Nil(t, schema.Maximum, "a float64 cannot hold the maximum of a 64-bit unsigned integer")
	})

	t.Run("uint32 keeps its exact maximum", func(t *testing.T) {
		schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(uint32(1)), "")

		require.NoError(t, err)
		require.NotNil(t, schema.Maximum)
		assert.InDelta(t, float64(math.MaxUint32), *schema.Maximum, 0)
	})

	t.Run("uint8 uses int32 format", func(t *testing.T) {
		v := reflect.ValueOf(uint8(1))
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"integer"}, schema.Type)
		assert.Equal(t, "int32", schema.Format)
	})

	t.Run("float32", func(t *testing.T) {
		v := reflect.ValueOf(float32(3.14))
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"number"}, schema.Type)
		assert.Equal(t, "float", schema.Format)
	})

	t.Run("float64", func(t *testing.T) {
		v := reflect.ValueOf(float64(3.14))
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"number"}, schema.Type)
		assert.Equal(t, "double", schema.Format)
	})

	t.Run("pointer to string is nullable", func(t *testing.T) {
		var s2 *string
		v := reflect.ValueOf(&s2).Elem()
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, schema.Type)
		require.NotNil(t, schema.Nullable)
		assert.True(t, *schema.Nullable)
	})

	t.Run("time.Time uses date-time format", func(t *testing.T) {
		v := reflect.ValueOf(time.Time{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, schema.Type)
		assert.Equal(t, "date-time", schema.Format)
	})

	t.Run("IDV7 uses uuid format", func(t *testing.T) {
		v := reflect.ValueOf(types.IDV7{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, schema.Type)
		assert.Equal(t, "uuid", schema.Format)
	})

	t.Run("NullIDV7 is nullable uuid", func(t *testing.T) {
		v := reflect.ValueOf(types.NullIDV7{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, schema.Type)
		assert.Equal(t, "uuid", schema.Format)
		require.NotNil(t, schema.Nullable)
		assert.True(t, *schema.Nullable)
	})

	t.Run("uuid and date-time schemas have no example, other fields keep theirs", func(t *testing.T) {
		type Row struct {
			ID        types.IDV7     `json:"id"                description:"Identifier"`
			ParentID  types.NullIDV7 `json:"parentId,omitzero" description:"Parent identifier"`
			CreatedAt time.Time      `json:"createdAt"         description:"Creation time"`
			Name      string         `json:"name"              description:"Name"              example:"Alice"`
		}
		schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(Row{}), "")
		require.NoError(t, err)

		prop := func(name string) *base.Schema {
			proxy, ok := schema.Properties.Get(name)
			require.True(t, ok, name)
			built, buildErr := proxy.BuildSchema()
			require.NoError(t, buildErr)
			return built
		}
		assert.Equal(t, "uuid", prop("id").Format)
		assert.Nil(t, prop("id").Example)
		assert.Nil(t, prop("parentId").Example)
		assert.Equal(t, "date-time", prop("createdAt").Format)
		assert.Nil(t, prop("createdAt").Example)
		require.NotNil(t, prop("name").Example)
		assert.Equal(t, "Alice", prop("name").Example.Value)
	})

	t.Run("Patch of IDV7 is nullable uuid", func(t *testing.T) {
		v := reflect.ValueOf(types.Patch[types.IDV7]{})
		schema, _, _, err := s.Openapi3Schema(v, "")

		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, schema.Type)
		assert.Equal(t, "uuid", schema.Format)
		require.NotNil(t, schema.Nullable)
		assert.True(t, *schema.Nullable)
	})

	t.Run("Patch of time is nullable date-time inside an object", func(t *testing.T) {
		type Body struct {
			DueDate types.Patch[time.Time] `json:"due_date,omitzero" description:"New due date"`
		}
		schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(Body{}), "")
		require.NoError(t, err)

		proxy, ok := schema.Properties.Get("due_date")
		require.True(t, ok)
		dueSchema, err := proxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, dueSchema.Type)
		assert.Equal(t, "date-time", dueSchema.Format)
		require.NotNil(t, dueSchema.Nullable)
		assert.True(t, *dueSchema.Nullable)
		assert.Equal(t, "New due date", dueSchema.Description)
		assert.NotContains(t, schema.Required, "due_date")
	})

	t.Run("Patch of string takes its element's length bounds", func(t *testing.T) {
		type Body struct {
			Position types.Patch[string] `json:"position,omitzero" validate:"omitempty,max=100"`
		}
		schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(Body{}), "")
		require.NoError(t, err)
		proxy, ok := schema.Properties.Get("position")
		require.True(t, ok)
		position, err := proxy.BuildSchema()
		require.NoError(t, err)
		assert.Equal(t, []string{"string"}, position.Type)
		require.NotNil(t, position.MaxLength)
		assert.Equal(t, int64(100), *position.MaxLength)
	})

	t.Run("default and example tags", func(t *testing.T) {
		v := reflect.ValueOf("hello")
		schema, _, _, err := s.Openapi3Schema(v, `default:"world" example:"foo"`)

		require.NoError(t, err)
		require.NotNil(t, schema.Default)
		assert.Equal(t, "world", schema.Default.Value)
		require.NotNil(t, schema.Example)
		assert.Equal(t, "foo", schema.Example.Value)
	})

	t.Run("deprecated tag", func(t *testing.T) {
		v := reflect.ValueOf("old")
		schema, _, _, err := s.Openapi3Schema(v, `deprecated:""`)

		require.NoError(t, err)
		require.NotNil(t, schema.Deprecated)
		assert.True(t, *schema.Deprecated)
	})

	t.Run("description is returned", func(t *testing.T) {
		v := reflect.ValueOf("val")
		_, _, desc, err := s.Openapi3Schema(v, `description:"A field"`)

		require.NoError(t, err)
		assert.Equal(t, "A field", desc)
	})

	t.Run("unsupported type returns error", func(t *testing.T) {
		v := reflect.ValueOf(make(chan int))
		_, _, _, err := s.Openapi3Schema(v, "")

		require.Error(t, err)
		require.ErrorContains(t, err, "unsupported type")
	})
}

func Test_Server_Openapi3Schema_Validations(t *testing.T) {
	s := &rest.Server{}

	t.Run("required validation", func(t *testing.T) {
		v := reflect.ValueOf("val")
		_, required, _, err := s.Openapi3Schema(v, `validate:"required"`)

		require.NoError(t, err)
		assert.True(t, required)
	})

	t.Run("min on int", func(t *testing.T) {
		v := reflect.ValueOf(int32(0))
		schema, _, _, err := s.Openapi3Schema(v, `validate:"min=5"`)

		require.NoError(t, err)
		require.NotNil(t, schema.Minimum)
		assert.InDelta(t, float64(5), *schema.Minimum, 0)
	})

	t.Run("max on int", func(t *testing.T) {
		v := reflect.ValueOf(int32(0))
		schema, _, _, err := s.Openapi3Schema(v, `validate:"max=100"`)

		require.NoError(t, err)
		require.NotNil(t, schema.Maximum)
		assert.InDelta(t, float64(100), *schema.Maximum, 0)
	})

	t.Run("min on string sets MinLength", func(t *testing.T) {
		v := reflect.ValueOf("")
		schema, _, _, err := s.Openapi3Schema(v, `validate:"min=3"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MinLength)
		assert.Equal(t, int64(3), *schema.MinLength)
	})

	t.Run("max on string sets MaxLength", func(t *testing.T) {
		v := reflect.ValueOf("")
		schema, _, _, err := s.Openapi3Schema(v, `validate:"max=255"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MaxLength)
		assert.Equal(t, int64(255), *schema.MaxLength)
	})

	t.Run("min on slice sets MinItems", func(t *testing.T) {
		v := reflect.ValueOf([]string{})
		schema, _, _, err := s.Openapi3Schema(v, `validate:"min=1"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MinItems)
		assert.Equal(t, int64(1), *schema.MinItems)
	})

	t.Run("max on slice sets MaxItems", func(t *testing.T) {
		v := reflect.ValueOf([]string{})
		schema, _, _, err := s.Openapi3Schema(v, `validate:"max=50"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MaxItems)
		assert.Equal(t, int64(50), *schema.MaxItems)
	})

	t.Run("email validation", func(t *testing.T) {
		v := reflect.ValueOf("")
		schema, _, _, err := s.Openapi3Schema(v, `validate:"email"`)

		require.NoError(t, err)
		assert.Equal(t, "email", schema.Format)
		require.NotNil(t, schema.Example)
		assert.Equal(t, "john@doe.com", schema.Example.Value)
	})

	t.Run("email on non-string is rejected", func(t *testing.T) {
		v := reflect.ValueOf(int32(0))
		_, _, _, err := s.Openapi3Schema(v, `validate:"email"`)

		require.Error(t, err)
		require.ErrorContains(t, err, "email cannot be used on type")
	})

	t.Run("oneof sets enum", func(t *testing.T) {
		v := reflect.ValueOf("")
		schema, _, _, err := s.Openapi3Schema(v, `validate:"oneof=active inactive"`)

		require.NoError(t, err)
		require.Len(t, schema.Enum, 2)
		assert.Equal(t, "active", schema.Enum[0].Value)
		assert.Equal(t, "inactive", schema.Enum[1].Value)
	})

	t.Run("multiple validations combined", func(t *testing.T) {
		v := reflect.ValueOf("")
		schema, required, _, err := s.Openapi3Schema(v, `validate:"required,min=1,max=100"`)

		require.NoError(t, err)
		assert.True(t, required)
		require.NotNil(t, schema.MinLength)
		assert.Equal(t, int64(1), *schema.MinLength)
		require.NotNil(t, schema.MaxLength)
		assert.Equal(t, int64(100), *schema.MaxLength)
	})

	t.Run("min on float", func(t *testing.T) {
		v := reflect.ValueOf(float64(0))
		schema, _, _, err := s.Openapi3Schema(v, `validate:"min=1.5"`)

		require.NoError(t, err)
		require.NotNil(t, schema.Minimum)
		assert.InDelta(t, 1.5, *schema.Minimum, 0)
	})

	t.Run("min on uint", func(t *testing.T) {
		v := reflect.ValueOf(uint32(0))
		schema, _, _, err := s.Openapi3Schema(v, `validate:"min=10"`)

		require.NoError(t, err)
		require.NotNil(t, schema.Minimum)
		assert.InDelta(t, float64(10), *schema.Minimum, 0)
	})

	t.Run("invalid min value returns error", func(t *testing.T) {
		v := reflect.ValueOf(int32(0))
		_, _, _, err := s.Openapi3Schema(v, `validate:"min=abc"`)

		require.Error(t, err)
		require.ErrorContains(t, err, "minimum")
	})

	t.Run("invalid max value returns error", func(t *testing.T) {
		v := reflect.ValueOf(int32(0))
		_, _, _, err := s.Openapi3Schema(v, `validate:"max=xyz"`)

		require.Error(t, err)
		require.ErrorContains(t, err, "maximum")
	})

	t.Run("max on map sets MaxProperties", func(t *testing.T) {
		v := reflect.ValueOf(map[string]string{})
		schema, _, _, err := s.Openapi3Schema(v, `validate:"max=10"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MaxProperties)
		assert.Equal(t, int64(10), *schema.MaxProperties)
	})

	t.Run("min on map sets MinProperties", func(t *testing.T) {
		v := reflect.ValueOf(map[string]string{})
		schema, _, _, err := s.Openapi3Schema(v, `validate:"min=1"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MinProperties)
		assert.Equal(t, int64(1), *schema.MinProperties)
	})

	t.Run("max on pointer string sets MaxLength", func(t *testing.T) {
		str := "hello"
		v := reflect.ValueOf(&str)
		schema, _, _, err := s.Openapi3Schema(v, `validate:"max=128"`)

		require.NoError(t, err)
		require.NotNil(t, schema.MaxLength)
		assert.Equal(t, int64(128), *schema.MaxLength)
	})

	t.Run("max on pointer int sets Maximum", func(t *testing.T) {
		num := int32(0)
		v := reflect.ValueOf(&num)
		schema, _, _, err := s.Openapi3Schema(v, `validate:"max=100"`)

		require.NoError(t, err)
		require.NotNil(t, schema.Maximum)
		assert.InDelta(t, float64(100), *schema.Maximum, 0)
	})

	t.Run("omitempty is not required", func(t *testing.T) {
		v := reflect.ValueOf("")
		_, required, _, err := s.Openapi3Schema(v, `validate:"omitempty,max=64"`)

		require.NoError(t, err)
		assert.False(t, required)
	})

	t.Run("omitnil is not required", func(t *testing.T) {
		str := "hello"
		v := reflect.ValueOf(&str)
		_, required, _, err := s.Openapi3Schema(v, `validate:"omitnil,max=128"`)

		require.NoError(t, err)
		assert.False(t, required)
	})

	t.Run("omitzero is not required", func(t *testing.T) {
		v := reflect.ValueOf("")
		_, required, _, err := s.Openapi3Schema(v, `validate:"omitzero,max=64"`)

		require.NoError(t, err)
		assert.False(t, required)
	})
}

func Test_Openapi3CleanPath(t *testing.T) {
	t.Run("no regex", func(t *testing.T) {
		assert.Equal(t, "/users/{id}", rest.Openapi3CleanPath("/users/{id}"))
	})

	t.Run("single regex param", func(t *testing.T) {
		assert.Equal(t, "/users/{id}/names/{workspace}", rest.Openapi3CleanPath("/users/{id}/names/{workspace:.*}"))
	})

	t.Run("multiple regex params", func(t *testing.T) {
		assert.Equal(t, "/{a}/{b}", rest.Openapi3CleanPath("/{a:[0-9]+}/{b:[a-z]+}"))
	})

	t.Run("no params", func(t *testing.T) {
		assert.Equal(t, "/static/path", rest.Openapi3CleanPath("/static/path"))
	})
}

func Test_Openapi3PathParamPatterns(t *testing.T) {
	t.Run("no regex returns nil", func(t *testing.T) {
		assert.Nil(t, rest.Openapi3PathParamPatterns("/users/{id}"))
	})

	t.Run("extracts single pattern", func(t *testing.T) {
		patterns := rest.Openapi3PathParamPatterns("/users/{id}/names/{workspace:.*}")
		require.Len(t, patterns, 1)
		assert.Equal(t, ".*", patterns["workspace"])
	})

	t.Run("extracts multiple patterns", func(t *testing.T) {
		patterns := rest.Openapi3PathParamPatterns("/{a:[0-9]+}/{b:[a-z]+}")
		require.Len(t, patterns, 2)
		assert.Equal(t, "[0-9]+", patterns["a"])
		assert.Equal(t, "[a-z]+", patterns["b"])
	})

	t.Run("no params returns nil", func(t *testing.T) {
		assert.Nil(t, rest.Openapi3PathParamPatterns("/static/path"))
	})
}

func Test_Openapi3FlatFields(t *testing.T) {
	t.Run("embedded field shadowed by outer struct is deduplicated", func(t *testing.T) {
		type Inner struct {
			ID   string `header:"x-id"`
			Name string `header:"x-name"`
		}
		type Outer struct {
			Inner

			ID string `header:"x-id" validate:"required"`
		}

		fields := rest.Openapi3FlatFields(reflect.ValueOf(Outer{}))

		names := make([]string, len(fields))
		for i, f := range fields {
			names[i] = f.StructField.Name
		}
		assert.Equal(t, []string{"ID", "Name"}, names)
		// The outer (shadowing) field should win, carrying validate:"required".
		assert.Equal(t, "required", fields[0].StructField.Tag.Get("validate"))
	})

	t.Run("no duplicates without shadowing", func(t *testing.T) {
		type Inner struct {
			Name string `json:"name"`
		}
		type Outer struct {
			Inner

			Age int `json:"age"`
		}

		fields := rest.Openapi3FlatFields(reflect.ValueOf(Outer{}))

		names := make([]string, len(fields))
		for i, f := range fields {
			names[i] = f.StructField.Name
		}
		assert.Equal(t, []string{"Name", "Age"}, names)
	})

	t.Run("nil pointer embed is handled", func(t *testing.T) {
		type Inner struct {
			Name string `json:"name"`
		}
		type Outer struct {
			*Inner

			Age int `json:"age"`
		}

		fields := rest.Openapi3FlatFields(reflect.ValueOf(Outer{}))

		names := make([]string, len(fields))
		for i, f := range fields {
			names[i] = f.StructField.Name
		}
		assert.Equal(t, []string{"Name", "Age"}, names)
	})
}

func Test_Openapi3DetectAuthEmbed(t *testing.T) {
	t.Run("auth package types", func(t *testing.T) {
		type Input struct {
			auth.AuthenticatedUser
		}
		assert.Equal(t, "authentifiedUser", rest.Openapi3DetectAuthEmbed(&Input{}))
	})

	t.Run("auth instance admin", func(t *testing.T) {
		type Input struct {
			auth.AuthenticatedInstanceAdmin
		}
		assert.Equal(t, "authentifiedInstanceAdmin", rest.Openapi3DetectAuthEmbed(&Input{}))
	})

	t.Run("workspace admin", func(t *testing.T) {
		type Input struct {
			workspace.AuthenticatedWorkspaceAdmin
		}
		assert.Equal(t, "authentifiedWorkspaceAdmin", rest.Openapi3DetectAuthEmbed(&Input{}))
	})

	t.Run("workspace user", func(t *testing.T) {
		type Input struct {
			workspace.AuthenticatedWorkspaceUser
		}
		assert.Equal(t, "authentifiedWorkspaceUser", rest.Openapi3DetectAuthEmbed(&Input{}))
	})

	t.Run("no auth embed", func(t *testing.T) {
		type Input struct {
			Name string
		}
		assert.Empty(t, rest.Openapi3DetectAuthEmbed(&Input{}))
	})

	t.Run("nil input", func(t *testing.T) {
		assert.Empty(t, rest.Openapi3DetectAuthEmbed((*struct{})(nil)))
	})

	t.Run("non-struct input", func(t *testing.T) {
		assert.Empty(t, rest.Openapi3DetectAuthEmbed("string"))
	})
}

func Test_Server_Openapi3Schema_RawAndBytes(t *testing.T) {
	s := &rest.Server{}
	type Payloads struct {
		Data   json.RawMessage `json:"data"`
		Cipher []byte          `json:"cipher" validate:"max=65536"`
		Keys   [][]byte        `json:"keys"`
		Counts []int           `json:"counts" validate:"max=20"`
	}
	schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(Payloads{}), "")
	require.NoError(t, err)
	prop := func(name string) *base.Schema {
		t.Helper()
		proxy, ok := schema.Properties.Get(name)
		require.True(t, ok)
		out, buildErr := proxy.BuildSchema()
		require.NoError(t, buildErr)
		return out
	}

	t.Run("raw JSON is a free-form object", func(t *testing.T) {
		data := prop("data")
		assert.Equal(t, []string{"object"}, data.Type)
		require.NotNil(t, data.AdditionalProperties)
		assert.True(t, data.AdditionalProperties.B)
	})

	t.Run("bytes are a base64 string, bounded in base64 characters", func(t *testing.T) {
		cipher := prop("cipher")
		assert.Equal(t, []string{"string"}, cipher.Type)
		assert.Equal(t, "byte", cipher.Format)
		require.NotNil(t, cipher.MaxLength)
		assert.Equal(t, int64(87384), *cipher.MaxLength)
		assert.Nil(t, cipher.MaxItems)
	})

	t.Run("a list of byte slices is an array of base64 strings", func(t *testing.T) {
		keys := prop("keys")
		assert.Equal(t, []string{"array"}, keys.Type)
		item, buildErr := keys.Items.A.BuildSchema()
		require.NoError(t, buildErr)
		assert.Equal(t, []string{"string"}, item.Type)
		assert.Equal(t, "byte", item.Format)
	})

	t.Run("other slices are arrays", func(t *testing.T) {
		counts := prop("counts")
		assert.Equal(t, []string{"array"}, counts.Type)
		require.NotNil(t, counts.MaxItems)
		assert.Equal(t, int64(20), *counts.MaxItems)
	})
}

func Test_Server_Openapi3Schema_Validators(t *testing.T) {
	s := &rest.Server{}
	type Inputs struct {
		Key      []byte            `json:"key"                validate:"required,len=32"`
		Code     string            `json:"code"               validate:"len=6,number"`
		Waveform []int             `json:"waveform"           validate:"max=256,dive,min=0,max=255"`
		Options  []string          `json:"options"            validate:"min=2,max=20,dive,max=800"`
		Matrix   [][]int           `json:"matrix"             validate:"dive,max=3,dive,min=1"`
		Tags     map[string]string `json:"tags"               validate:"dive,max=40"`
		Day      string            `json:"day"                validate:"datetime=2006-01-02"`
		Stamp    string            `json:"stamp"              validate:"datetime=2006-01-02T15:04:05Z07:00"`
		Email    string            `json:"email,omitempty"    validate:"required_without=Token,omitempty,email"`
		Token    string            `json:"token,omitempty"    validate:"required_without_all=Email Code,max=64"`
		Method   string            `json:"method"             validate:"required,eq=S256"`
		Version  int               `json:"version"            validate:"eq=2"`
		Pair     []string          `json:"pair"               validate:"eq=2"`
		Markdown string            `json:"markdown,omitempty" validate:"excluded_with=Email,max=12"`
		Base     int               `json:"base,omitempty"     validate:"excluded_without=Markdown,min=1"`
	}
	schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(Inputs{}), "")
	require.NoError(t, err)
	prop := func(name string) *base.Schema {
		t.Helper()
		proxy, ok := schema.Properties.Get(name)
		require.True(t, ok)
		out, buildErr := proxy.BuildSchema()
		require.NoError(t, buildErr)
		return out
	}
	items := func(sc *base.Schema) *base.Schema {
		t.Helper()
		out, buildErr := sc.Items.A.BuildSchema()
		require.NoError(t, buildErr)
		return out
	}

	t.Run("len sets both bounds, in base64 characters for bytes", func(t *testing.T) {
		key := prop("key")
		assert.Equal(t, int64(44), *key.MinLength)
		assert.Equal(t, int64(44), *key.MaxLength)
		code := prop("code")
		assert.Equal(t, int64(6), *code.MinLength)
		assert.Equal(t, int64(6), *code.MaxLength)
		assert.Contains(t, schema.Required, "key")
	})

	t.Run("validators after dive apply to the items", func(t *testing.T) {
		waveform := prop("waveform")
		assert.Equal(t, int64(256), *waveform.MaxItems)
		sample := items(waveform)
		assert.InDelta(t, 0, *sample.Minimum, 0)
		assert.InDelta(t, 255, *sample.Maximum, 0)

		options := prop("options")
		assert.Equal(t, int64(2), *options.MinItems)
		assert.Equal(t, int64(800), *items(options).MaxLength)
		assert.Nil(t, options.MaxLength)
	})

	t.Run("dives nest, and reach map values", func(t *testing.T) {
		row := items(prop("matrix"))
		assert.Equal(t, int64(3), *row.MaxItems)
		assert.InDelta(t, 1, *items(row).Minimum, 0)

		value, buildErr := prop("tags").AdditionalProperties.A.BuildSchema()
		require.NoError(t, buildErr)
		assert.Equal(t, int64(40), *value.MaxLength)
	})

	t.Run("a field required depending on others is optional, its other rules kept", func(t *testing.T) {
		assert.NotContains(t, schema.Required, "email")
		assert.NotContains(t, schema.Required, "token")
		assert.Equal(t, "email", prop("email").Format)
		assert.Equal(t, int64(64), *prop("token").MaxLength)
	})

	t.Run("a field refused depending on others is optional, its other rules kept", func(t *testing.T) {
		assert.NotContains(t, schema.Required, "markdown")
		assert.NotContains(t, schema.Required, "base")
		assert.Equal(t, int64(12), *prop("markdown").MaxLength)
		assert.InDelta(t, 1, *prop("base").Minimum, 0)
	})

	t.Run("eq is an enum of one value, or an exact length", func(t *testing.T) {
		method := prop("method")
		require.Len(t, method.Enum, 1)
		assert.Equal(t, "S256", method.Enum[0].Value)
		assert.Contains(t, schema.Required, "method")
		version := prop("version")
		require.Len(t, version.Enum, 1)
		assert.Equal(t, "2", version.Enum[0].Value)
		assert.Equal(t, "!!int", version.Enum[0].Tag)
		pair := prop("pair")
		assert.Empty(t, pair.Enum)
		assert.Equal(t, int64(2), *pair.MinItems)
		assert.Equal(t, int64(2), *pair.MaxItems)
	})

	t.Run("digits become a pattern", func(t *testing.T) {
		assert.Equal(t, "^[0-9]+$", prop("code").Pattern)
	})

	t.Run("datetime layouts become formats", func(t *testing.T) {
		assert.Equal(t, "date", prop("day").Format)
		assert.Equal(t, "date-time", prop("stamp").Format)
		assert.Nil(t, prop("stamp").Example, "date-time values have no example")
	})
}

func Test_Server_Openapi3Schema_YAML11Values(t *testing.T) {
	s := &rest.Server{}
	type Inputs struct {
		Email string `json:"email" validate:"required,oneof=batched daily off"`
		Reply string `json:"reply" validate:"oneof=yes no maybe"`
	}
	schema, _, _, err := s.Openapi3Schema(reflect.ValueOf(Inputs{}), "")
	require.NoError(t, err)
	enum := func(name string) string {
		t.Helper()
		proxy, ok := schema.Properties.Get(name)
		require.True(t, ok)
		prop, buildErr := proxy.BuildSchema()
		require.NoError(t, buildErr)
		out, marshalErr := yaml.Marshal(prop.Enum)
		require.NoError(t, marshalErr)
		return string(out)
	}
	// YAML 1.1 parsers read plain off, yes and no as booleans.
	assert.Equal(t, "- batched\n- daily\n- \"off\"\n", enum("email"))
	assert.Equal(t, "- \"yes\"\n- \"no\"\n- maybe\n", enum("reply"))
}

type specsOutput struct {
	Name string `json:"name" description:"Name"`
}

type specsAuthInput struct {
	auth.AuthenticatedUser

	ID string `path:"id" description:"Item id"`
}

type specsAnonInput struct {
	Page int `query:"page" description:"Page"`
}

type specsBodyInput struct {
	auth.AuthenticatedUser

	Name string `json:"name" description:"Name"`
}

// renderSpecs serves a small API with rate limits enabled and returns its OpenAPI specification,
// requested with the given Accept-Language header.
func renderSpecs(t *testing.T, acceptLanguage string) []byte {
	t.Helper()
	return renderSpecsOf(t, rest.Config{
		RateLimit: ratelimit.Config{Enabled: true, Anonymous: 100, Authenticated: 200},
	}, acceptLanguage, addSpecsRoutes)
}

// addSpecsRoutes registers the routes of the small API that renderSpecs serves.
func addSpecsRoutes(s *rest.Server) {
	rest.AddRoute(
		s,
		"items",
		http.MethodGet,
		"/{id}",
		func(_ context.Context, _ specsAuthInput) (route.Response, error) {
			return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
		},
		route.WithResponse(http.StatusOK, &specsOutput{}, "Item"),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{}, "Item does not exist"),
	)
	rest.AddRoute(s, "items", http.MethodGet, "", func(_ context.Context, _ specsAnonInput) (route.Response, error) {
		return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
	}, route.WithResponse(http.StatusOK, &specsOutput{}, "Items"))
	rest.AddRoute(s, "items", http.MethodPost, "", func(_ context.Context, _ specsBodyInput) (route.Response, error) {
		return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
	}, route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &specsOutput{}, "Created"),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{}, "Item does not exist"))
}

// renderSpecsOf serves the routes registered by add, with the given configuration, and returns the
// specification requested with the given Accept-Language header.
func renderSpecsOf(t *testing.T, cfg rest.Config, acceptLanguage string, add func(*rest.Server)) []byte {
	t.Helper()
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, cfg, zap.NewNop())
	add(s)
	require.NoError(t, s.ReloadDocs(t.Context(), docsSettings{specs: true}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rest.OpenAPISpecsPath, nil)
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}
	// The server installs the locale middleware when it starts, which tests do not run: wrap the handler with it.
	rec := httptest.NewRecorder()
	(&locale.Middleware{}).Middleware(s.Handler()).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.Bytes()
}

// specsDig walks a decoded YAML document by keys, failing the test when a key is missing.
func specsDig(t *testing.T, node any, keys ...string) any {
	t.Helper()
	for _, key := range keys {
		m, ok := node.(map[string]any)
		require.True(t, ok, "%q is not a mapping", key)
		node, ok = m[key]
		require.True(t, ok, "missing key %q", key)
	}
	return node
}

// Test_Server_OpenAPISpecs_SharedComponents checks that the specification parses, that its references
// resolve, and that the shared responses and headers are references in the rendered YAML.
func Test_Server_OpenAPISpecs_SharedComponents(t *testing.T) {
	spec := renderSpecs(t, "")
	doc, err := libopenapi.NewDocument(spec)
	require.NoError(t, err)
	model, err := doc.BuildV3Model()
	require.NoError(t, err, "the specification must parse and every reference must resolve")

	// The model resolves references as it reads them, so the reference shape is checked on the YAML.
	var raw map[string]any
	require.NoError(t, yaml.Unmarshal(spec, &raw))

	t.Run("no rate-limit header is declared under components", func(t *testing.T) {
		// The fixture has no paginated route: the document has no component header at all.
		assert.NotContains(t, specsDig(t, raw, "components"), "headers")
	})

	t.Run("the info description describes the rate-limit headers once", func(t *testing.T) {
		description := specsDig(t, raw, "info", "description").(string)
		for _, name := range []string{"X-Ratelimit-Limit", "X-Ratelimit-Remaining", "X-Ratelimit-Reset"} {
			assert.Contains(t, description, name)
		}
		assert.Contains(t, description, "x-ratelimit-anonymous")
	})

	t.Run("a 429 is a reference to the shared component, which resolves", func(t *testing.T) {
		ref := specsDig(t, raw, "paths", "/items/{id}", "get", "responses", "429")
		assert.Equal(t, map[string]any{"$ref": "#/components/responses/error429"}, ref)

		item, ok := model.Model.Paths.PathItems.Get("/items/{id}")
		require.True(t, ok)
		resp, ok := item.Get.Responses.Codes.Get("429")
		require.True(t, ok)
		assert.Equal(t, "Too many requests", resp.Description)

		shared, ok := model.Model.Components.Responses.Get("error429")
		require.True(t, ok)
		assert.Equal(t, "Too many requests", shared.Description)
	})

	t.Run("the shared 429 carries no rate-limit headers, as before", func(t *testing.T) {
		shared := specsDig(t, raw, "components", "responses", "error429")
		assert.NotContains(t, shared, "headers")
	})

	t.Run("responses carry no rate-limit headers", func(t *testing.T) {
		resp := specsDig(t, raw, "paths", "/items/{id}", "get", "responses", "200")
		assert.NotContains(t, resp, "$ref", "a success response stays inline")
		assert.NotContains(t, resp, "headers")
		shared := specsDig(t, raw, "components", "responses", "error429")
		assert.NotContains(t, shared, "headers")
	})

	t.Run("an identical error shared by two operations points at one component", func(t *testing.T) {
		get := specsDig(t, raw, "paths", "/items/{id}", "get", "responses", "404")
		post := specsDig(t, raw, "paths", "/items", "post", "responses", "404")
		assert.Equal(t, map[string]any{"$ref": "#/components/responses/error404"}, get)
		assert.Equal(t, get, post)
	})

	t.Run("a success response that differs stays inline", func(t *testing.T) {
		resp := specsDig(t, raw, "paths", "/items", "post", "responses", "201")
		assert.NotContains(t, resp, "$ref")
		assert.Equal(t, "Created", specsDig(t, resp, "description"))
	})
}

// Test_Server_OpenAPISpecs_LocalizedComponents checks that the shared components are built with the
// locale of the request, like the operations that reference them.
func Test_Server_OpenAPISpecs_LocalizedComponents(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleFrFR)
	require.NoError(t, err)
	require.NoError(t, loc.Load(t.Context(), nil))

	doc, err := libopenapi.NewDocument(renderSpecs(t, "fr-FR"))
	require.NoError(t, err)
	model, err := doc.BuildV3Model()
	require.NoError(t, err)

	shared, ok := model.Model.Components.Responses.Get("error429")
	require.True(t, ok)
	assert.Equal(t, "Trop de requêtes", shared.Description)
	assert.Contains(t, model.Model.Info.Description, "Les réponses limitées en débit portent X-Ratelimit-Limit")
}

type componentsProjectInput struct {
	workspace.AuthenticatedWorkspaceUser

	ProjectID string `path:"id" description:"Identifier of the project"`
}

type componentsDocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID string `path:"id" description:"Identifier of the document"`
}

type componentsChatInput struct {
	workspace.AuthenticatedWorkspaceUser

	ChatID string `path:"id" description:"Identifier of the chat"`
}

type componentsAnyChatInput struct {
	workspace.AuthenticatedWorkspaceUser

	ChatID string `path:"id" description:"Identifier of the chat, thread or call"`
}

type componentsRangeInput struct {
	workspace.AuthenticatedWorkspaceUser

	Range string `header:"range" description:"Range of the items to return"`
}

type componentsPublicInput struct {
	workspace.OptionalWorkspace
}

type componentsPlainInput struct {
	Page int `query:"page" description:"Page"`
}

// addComponentsRoutes registers routes that share responses, parameters, headers and security defaults.
func addComponentsRoutes(s *rest.Server) {
	ok := route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}
	project := func(_ context.Context, _ componentsProjectInput) (route.Response, error) { return ok, nil }
	document := func(_ context.Context, _ componentsDocumentInput) (route.Response, error) { return ok, nil }
	ranged := func(_ context.Context, _ componentsRangeInput) (route.Response, error) { return ok, nil }
	public := func(_ context.Context, _ componentsPublicInput) (route.Response, error) { return ok, nil }
	plain := func(_ context.Context, _ componentsPlainInput) (route.Response, error) { return ok, nil }
	notFound := func(text string) route.Option {
		return route.WithResponse(http.StatusNotFound, &resterrors.Error{}, text)
	}

	rest.AddRoute(s, "projects", http.MethodGet, "/{id}", project,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Project"), notFound("Project does not exist"))
	rest.AddRoute(s, "projects", http.MethodPatch, "/{id}", project,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Project"), notFound("Project does not exist"))
	rest.AddRoute(s, "projects", http.MethodGet, "/{id}/tasks", project,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Tasks"), notFound("Project does not exist"))
	rest.AddRoute(s, "projects", http.MethodGet, "/{id}/slow", project,
		route.WithRouteTimeout(45*time.Second),
		route.WithResponse(http.StatusOK, &specsOutput{}, "Slow project"), notFound("Project does not exist"))
	rest.AddRoute(s, "documents", http.MethodGet, "/{id}", document,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Document"), notFound("Document does not exist"))
	rest.AddRoute(s, "documents", http.MethodDelete, "/{id}",
		func(_ context.Context, _ componentsDocumentInput) (route.Response, error) {
			return route.Response{StatusCode: http.StatusNoContent}, nil
		},
		route.WithResponse(http.StatusNoContent, nil, "Document deleted"), notFound("Document does not exist"))
	chat := func(_ context.Context, _ componentsChatInput) (route.Response, error) { return ok, nil }
	rest.AddRoute(s, "chats", http.MethodGet, "/{id}", chat,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Chat"), notFound("Chat does not exist"))
	rest.AddRoute(s, "chats", http.MethodPatch, "/{id}", chat,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Chat"), notFound("Chat does not exist"))
	anyChat := func(_ context.Context, _ componentsAnyChatInput) (route.Response, error) { return ok, nil }
	rest.AddRoute(s, "chats", http.MethodPut, "/{id}", anyChat,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Chat"), notFound("Chat does not exist"))
	rest.AddRoute(s, "chats", http.MethodDelete, "/{id}", anyChat,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Chat"), notFound("Chat does not exist"))
	rest.AddRoute(s, "documents", http.MethodGet, "", ranged,
		route.WithPagination(), route.WithPaginatedResponse(&specsOutput{}, "Documents"))
	rest.AddRoute(s, "documents", http.MethodGet, "/archived", ranged,
		route.WithPagination(), route.WithPaginatedResponse(&specsOutput{}, "Archived documents"))
	rest.AddRoute(s, "public", http.MethodGet, "/a", public,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Public A"), notFound("Resource not found"))
	rest.AddRoute(s, "public", http.MethodGet, "/b", public,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Public B"), notFound("Resource not found"))
	rest.AddRoute(s, "public", http.MethodGet, "/c", public,
		route.WithResponse(http.StatusOK, &specsOutput{}, "Public C"), notFound("Project does not exist."))
	rest.AddRoute(s, "public", http.MethodGet, "/d", public,
		route.WithoutRatelimitAnonymous(),
		route.WithResponse(http.StatusOK, &specsOutput{}, "Public D"), notFound("Project does not exist."))
	rest.AddRoute(s, "public", http.MethodGet, "/e", plain,
		route.WithRatelimitAnonymous(50),
		route.WithResponse(http.StatusOK, &specsOutput{}, "Public E"))
}

// componentsSpecs renders the specification of addComponentsRoutes, with rate limits and a 30 seconds default timeout.
func componentsSpecs(t *testing.T, acceptLanguage string) []byte {
	t.Helper()
	return renderSpecsOf(t, rest.Config{
		RateLimit: ratelimit.Config{Enabled: true, Anonymous: 100, Authenticated: 200},
		Timeout:   timeout.Config{Default: 30 * time.Second},
	}, acceptLanguage, addComponentsRoutes)
}

// specsCheckRefs fails the test for each $ref of the decoded document that does not resolve within it.
func specsCheckRefs(t *testing.T, root map[string]any) {
	t.Helper()
	var walk func(node any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if ref, ok := n["$ref"].(string); ok {
				var cur any = root
				for key := range strings.SplitSeq(strings.TrimPrefix(ref, "#/"), "/") {
					m, isMap := cur.(map[string]any)
					require.True(t, isMap, "reference %s", ref)
					cur, isMap = m[key]
					require.True(t, isMap, "unresolved reference %s", ref)
				}
			}
			for _, v := range n {
				walk(v)
			}
		case []any:
			for _, v := range n {
				walk(v)
			}
		}
	}
	walk(root)
}

// specsNames lists the sorted keys of a mapping under components.
func specsNames(t *testing.T, raw map[string]any, section string) []string {
	t.Helper()
	var names []string
	for name := range specsDig(t, raw, "components", section).(map[string]any) {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// specsCheckNoRatelimitHeaders fails the test for each response of the decoded document, shared or inline, that
// declares an X-Ratelimit-* header.
func specsCheckNoRatelimitHeaders(t *testing.T, raw map[string]any) {
	t.Helper()
	hasRatelimit := func(resp any) bool {
		hdrs, _ := resp.(map[string]any)["headers"].(map[string]any)
		for name := range hdrs {
			if strings.HasPrefix(strings.ToLower(name), "x-ratelimit-") {
				return true
			}
		}
		return false
	}
	for _, name := range specsNames(t, raw, "responses") {
		assert.False(t, hasRatelimit(specsDig(t, raw, "components", "responses", name)), name)
	}
	for path, item := range specsDig(t, raw, "paths").(map[string]any) {
		for method, op := range item.(map[string]any) {
			operation, _ := op.(map[string]any)
			responses, _ := operation["responses"].(map[string]any)
			for code, resp := range responses {
				assert.False(t, hasRatelimit(resp), "%s %s %s", path, method, code)
			}
		}
	}
}

// specsParamRefs lists the $ref of the parameters of an operation.
func specsParamRefs(t *testing.T, op any) []string {
	t.Helper()
	var refs []string
	for _, p := range specsDig(t, op, "parameters").([]any) {
		if ref, ok := p.(map[string]any)["$ref"].(string); ok {
			refs = append(refs, ref)
		}
	}
	slices.Sort(refs)
	return refs
}

// Test_Server_OpenAPISpecs_Components checks the names and the shared parts of the specification: error responses
// named after their description, parameters and headers defined once, the security and per-route defaults at the root.
func Test_Server_OpenAPISpecs_Components(t *testing.T) {
	spec := componentsSpecs(t, "")
	doc, err := libopenapi.NewDocument(spec)
	require.NoError(t, err)
	_, err = doc.BuildV3Model()
	require.NoError(t, err, "the specification must parse and every reference must resolve")

	var raw map[string]any
	require.NoError(t, yaml.Unmarshal(spec, &raw))
	specsCheckRefs(t, raw)

	t.Run("error responses are named after their description", func(t *testing.T) {
		responses := specsNames(t, raw, "responses")
		for _, name := range responses {
			assert.NotContains(t, name, "RateLimit")
		}
		assert.Contains(t, responses, "error429", "generic responses are plain")
		assert.Contains(t, responses, "error400", "the server's default text keeps the plain name")
		assert.Contains(t, responses, "error500", "the server's default text keeps the plain name")
		// The default error responses exist once: the variants that differ only by rate-limit headers are merged.
		assert.NotContains(t, responses, "error400RequestIsInvalid")
		assert.NotContains(t, responses, "error422RequestParametersAreInvalid")
		assert.NotContains(t, responses, "error500AServerErrorOccurred")
		// The same default text with pagination headers is suffixed, the plain name keeps the variant without them.
		assert.Contains(t, responses, "error400Paginated", "the default text with pagination headers")
		assert.Contains(t, responses, "error500Paginated", "the default text with pagination headers")
		assert.NotContains(t, responses, "error404", "a code without a server default text names every variant")
		assert.Contains(t, responses, "error404ResourceNotFound")
		assert.Contains(t, responses, "error404DocumentDoesNotExist")
		// Two different texts give the same words: both get a hash of their response.
		hashed := regexp.MustCompile(`^error404ProjectDoesNotExist[0-9a-f]{8}$`)
		var found []string
		for _, name := range responses {
			if hashed.MatchString(name) {
				found = append(found, name)
			}
		}
		assert.Len(t, found, 2, "responses: %v", responses)
		assert.NotContains(t, responses, "error404ProjectDoesNotExist")
	})

	t.Run("parameters used by several operations are defined once and referenced", func(t *testing.T) {
		// The colliding path ids are named after the identifier they describe, whatever the count of their uses.
		assert.Equal(t, []string{
			"ChatIdPath",
			"ChatThreadOrCallIdPath",
			"DocumentIdPath",
			"ProjectIdPath",
			"RangeHeader",
			"WorkspaceHeader",
			"WorkspaceHeaderOptional",
		}, specsNames(t, raw, "parameters"))

		workspace := specsDig(t, raw, "components", "parameters", "WorkspaceHeader")
		assert.Equal(t, "x-busypeople-workspace", specsDig(t, workspace, "name"))
		assert.Equal(t, "header", specsDig(t, workspace, "in"))

		get := specsDig(t, raw, "paths", "/projects/{id}", "get")
		assert.Equal(t, []string{"#/components/parameters/ProjectIdPath", "#/components/parameters/WorkspaceHeader"},
			specsParamRefs(t, get))
		doc := specsDig(t, raw, "paths", "/documents/{id}", "get")
		assert.Equal(t, []string{"#/components/parameters/DocumentIdPath",
			"#/components/parameters/WorkspaceHeader"}, specsParamRefs(t, doc))
		chat := specsDig(t, raw, "paths", "/chats/{id}", "get")
		assert.Equal(t, []string{"#/components/parameters/ChatIdPath", "#/components/parameters/WorkspaceHeader"},
			specsParamRefs(t, chat))
		// Its words, cut at the comma, are the ones of ChatIdPath: it is named after its whole description.
		anyChat := specsDig(t, raw, "paths", "/chats/{id}", "put")
		assert.Equal(t, []string{"#/components/parameters/ChatThreadOrCallIdPath",
			"#/components/parameters/WorkspaceHeader"}, specsParamRefs(t, anyChat))
	})

	t.Run("no response declares rate-limit headers", func(t *testing.T) {
		specsCheckNoRatelimitHeaders(t, raw)
	})

	t.Run("pagination headers are references to components/headers", func(t *testing.T) {
		assert.Equal(t, []string{"Content-Range", "Link"}, specsNames(t, raw, "headers"))
		for _, name := range []string{"Content-Range", "Link"} {
			assert.NotEmpty(t, specsDig(t, raw, "components", "headers", name, "description"), name)
		}
		resp := specsDig(t, raw, "paths", "/documents", "get", "responses", "200")
		assert.Equal(t, map[string]any{"$ref": "#/components/headers/Content-Range"},
			specsDig(t, resp, "headers", "Content-Range"))
	})

	t.Run("the error of a paginated route is shared, with its content", func(t *testing.T) {
		ref := specsDig(t, raw, "paths", "/documents", "get", "responses", "416")
		assert.Equal(t, map[string]any{"$ref": "#/components/responses/error416"}, ref)
		assert.Contains(t, specsDig(t, raw, "components", "responses", "error416"), "content")
	})

	t.Run(
		"the security default sits at the root, and public operations carry an empty requirement",
		func(t *testing.T) {
			assert.Equal(t, []any{map[string]any{"authentifiedWorkspaceUser": []any{}}}, specsDig(t, raw, "security"))
			assert.NotContains(t, specsDig(t, raw, "paths", "/projects/{id}", "get"), "security",
				"an operation using the default inherits it")
			assert.Equal(t, []any{}, specsDig(t, raw, "paths", "/public/a", "get", "security"))
		},
	)

	t.Run("the timeout and rate-limit defaults sit at the root", func(t *testing.T) {
		assert.Equal(t, "30s", specsDig(t, raw, "x-timeout"))
		assert.Equal(t, "100", specsDig(t, raw, "x-ratelimit-anonymous"))
		assert.Equal(t, "200", specsDig(t, raw, "x-ratelimit-authenticated"))
	})

	t.Run("an operation keeps only the values that differ from the defaults", func(t *testing.T) {
		assert.NotContains(t, specsDig(t, raw, "paths", "/projects/{id}", "get"), "x-timeout")
		assert.Equal(t, "45s", specsDig(t, raw, "paths", "/projects/{id}/slow", "get", "x-timeout"))

		assert.NotContains(t, specsDig(t, raw, "paths", "/public/a", "get"), "x-ratelimit-anonymous")
		assert.Equal(t, "50", specsDig(t, raw, "paths", "/public/e", "get", "x-ratelimit-anonymous"))
		assert.Equal(t, "disabled", specsDig(t, raw, "paths", "/public/d", "get", "x-ratelimit-anonymous"))
	})
}

// Test_Server_OpenAPISpecs_ComponentNamesAreLocaleFree checks that a locale changes the text of the components,
// not their names.
func Test_Server_OpenAPISpecs_ComponentNamesAreLocaleFree(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleFrFR)
	require.NoError(t, err)
	require.NoError(t, loc.Load(t.Context(), nil))

	var en, fr map[string]any
	require.NoError(t, yaml.Unmarshal(componentsSpecs(t, ""), &en))
	require.NoError(t, yaml.Unmarshal(componentsSpecs(t, "fr-FR"), &fr))

	assert.Equal(t, specsNames(t, en, "responses"), specsNames(t, fr, "responses"))
	assert.Equal(t, specsNames(t, en, "parameters"), specsNames(t, fr, "parameters"))
}

// specsTag is an item nested in two outputs.
type specsTag struct {
	Name string `json:"name" description:"Tag name"`
}

type specsTaggedOutput struct {
	Tags []specsTag `json:"tags" description:"Tags"`
}

type specsOtherTaggedOutput struct {
	ByName map[string]specsTag `json:"by_name" description:"Tags by name"`
	Tags   []specsTag          `json:"tags"    description:"Tags"`
}

// specsSharedBody is a body two inputs embed.
type specsSharedBody struct {
	Name string `json:"name" description:"Name"`
}

type specsFirstBodyInput struct {
	auth.AuthenticatedUser
	specsSharedBody

	ID string `path:"id" description:"Item id"`
}

type specsSecondBodyInput struct {
	auth.AuthenticatedUser
	specsSharedBody
}

func Test_Server_OpenAPISpecs_SharedSchemas(t *testing.T) {
	spec := renderSpecsOf(t, rest.Config{}, "", func(s *rest.Server) {
		rest.AddRoute(
			s,
			"tagged",
			http.MethodGet,
			"/a",
			func(_ context.Context, _ specsAnonInput) (route.Response, error) {
				return route.Response{}, nil
			},
			route.WithResponse(http.StatusOK, &specsTaggedOutput{}, "A"),
		)
		rest.AddRoute(
			s,
			"tagged",
			http.MethodGet,
			"/b",
			func(_ context.Context, _ specsAnonInput) (route.Response, error) {
				return route.Response{}, nil
			},
			route.WithResponse(http.StatusOK, &specsOtherTaggedOutput{}, "B"),
		)
		rest.AddRoute(
			s,
			"tagged",
			http.MethodPost,
			"/{id}",
			func(_ context.Context, _ specsFirstBodyInput) (route.Response, error) {
				return route.Response{}, nil
			},
			route.WithDecodeBody(),
			route.WithResponse(http.StatusOK, &specsOutput{}, "C"),
		)
		rest.AddRoute(
			s,
			"tagged",
			http.MethodPost,
			"",
			func(_ context.Context, _ specsSecondBodyInput) (route.Response, error) {
				return route.Response{}, nil
			},
			route.WithDecodeBody(),
			route.WithResponse(http.StatusOK, &specsOutput{}, "D"),
		)
	})
	doc, err := libopenapi.NewDocument(spec)
	require.NoError(t, err)
	_, err = doc.BuildV3Model()
	require.NoError(t, err)
	var raw map[string]any
	require.NoError(t, yaml.Unmarshal(spec, &raw))
	specsCheckRefs(t, raw)

	t.Run("a named item type is one component wherever it is used", func(t *testing.T) {
		const ref = "#/components/schemas/rest_testspecsTag"
		schemas := specsNames(t, raw, "schemas")
		assert.Contains(t, schemas, "rest_testspecsTag")
		assert.Equal(t, ref, specsDig(t, raw, "components", "schemas", "rest_testspecsTaggedOutput",
			"properties", "tags", "items", "$ref"))
		assert.Equal(t, ref, specsDig(t, raw, "components", "schemas", "rest_testspecsOtherTaggedOutput",
			"properties", "tags", "items", "$ref"))
		assert.Equal(t, ref, specsDig(t, raw, "components", "schemas", "rest_testspecsOtherTaggedOutput",
			"properties", "by_name", "additionalProperties", "$ref"))
	})

	t.Run("inputs embedding the same body share its schema", func(t *testing.T) {
		schemas := specsNames(t, raw, "schemas")
		assert.Contains(t, schemas, "rest_testspecsSharedBody")
		assert.NotContains(t, schemas, "rest_testspecsFirstBodyInput")
		assert.NotContains(t, schemas, "rest_testspecsSecondBodyInput")
	})
}

// Test_Server_OpenAPISpecs_WithoutSpecs checks that a route kept out of the specification has no path
// and no tag in it, while it is still served.
func Test_Server_OpenAPISpecs_WithoutSpecs(t *testing.T) {
	spec := renderSpecsOf(t, rest.Config{}, "", func(s *rest.Server) {
		addSpecsRoutes(s)
		rest.AddRoute(
			s,
			"probes",
			http.MethodGet,
			"/ready",
			func(_ context.Context, _ specsAnonInput) (route.Response, error) {
				return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
			},
			route.WithResponse(http.StatusOK, &specsOutput{}, "Ready"),
			route.WithoutSpecs(),
		)
	})
	var raw map[string]any
	require.NoError(t, yaml.Unmarshal(spec, &raw))

	paths, ok := specsDig(t, raw, "paths").(map[string]any)
	require.True(t, ok)
	assert.Contains(t, paths, "/items/{id}")
	for path := range paths {
		assert.NotContains(t, path, "probes")
	}
	tags, ok := specsDig(t, raw, "tags").([]any)
	require.True(t, ok)
	for _, tag := range tags {
		assert.NotEqual(t, "probes", tag.(map[string]any)["name"])
	}
}
