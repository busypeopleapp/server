package rest

// OAPIDoc is the root of an OpenAPI v3 document
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#openapi-object
type OAPIDoc struct {
	OpenAPI    string                    `json:"openapi"            yaml:"openapi"` // Required
	Components OAPIComponents            `json:"components"         yaml:"components,omitempty"`
	Info       *OAPIInfo                 `json:"info"               yaml:"info"`  // Required
	Paths      map[string]*OAPIPathItem  `json:"paths"              yaml:"paths"` // Required
	Security   []OAPISecurityRequirement `json:"security,omitempty" yaml:"security,omitempty"`
	Servers    []OAPIServer              `json:"servers,omitempty"  yaml:"servers,omitempty"`
	Tags       []OAPITag                 `json:"tags,omitempty"     yaml:"tags,omitempty"`
}

// OAPIComponents is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#components-object
type OAPIComponents struct {
	Schemas    map[string]*OAPISchemaRef `json:"schemas,omitempty"    yaml:"schemas,omitempty"`
	Parameters map[string]*OAPIParameter `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	Headers    map[string]*OAPIParameter `json:"headers,omitempty"    yaml:"headers,omitempty"`
	Responses  map[string]OAPIResponse   `json:"responses,omitempty"  yaml:"responses,omitempty"`
	Examples   map[string]OAPIExample    `json:"examples,omitempty"   yaml:"examples,omitempty"`
	Callbacks  map[string]OAPICallback   `json:"callbacks,omitempty"  yaml:"callbacks,omitempty"`
}

// OAPIPathItem is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#path-item-object
type OAPIPathItem struct {
	Ref         string           `json:"$ref,omitempty"        yaml:"$ref,omitempty"`
	Summary     string           `json:"summary,omitempty"     yaml:"summary,omitempty"`
	Description string           `json:"description,omitempty" yaml:"description,omitempty"`
	Connect     *OAPIOperation   `json:"connect,omitempty"     yaml:"connect,omitempty"`
	Delete      *OAPIOperation   `json:"delete,omitempty"      yaml:"delete,omitempty"`
	Get         *OAPIOperation   `json:"get,omitempty"         yaml:"get,omitempty"`
	Head        *OAPIOperation   `json:"head,omitempty"        yaml:"head,omitempty"`
	Options     *OAPIOperation   `json:"options,omitempty"     yaml:"options,omitempty"`
	Patch       *OAPIOperation   `json:"patch,omitempty"       yaml:"patch,omitempty"`
	Post        *OAPIOperation   `json:"post,omitempty"        yaml:"post,omitempty"`
	Put         *OAPIOperation   `json:"put,omitempty"         yaml:"put,omitempty"`
	Trace       *OAPIOperation   `json:"trace,omitempty"       yaml:"trace,omitempty"`
	Servers     []Server         `json:"servers,omitempty"     yaml:"servers,omitempty"`
	Parameters  []*OAPIParameter `json:"parameters,omitempty"  yaml:"parameters,omitempty"`
}

// OAPIOperation represents "operation" specified by" OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#operation-object
type OAPIOperation struct {
	Description string                    `json:"description,omitempty" yaml:"description,omitempty"`
	OperationID string                    `json:"operationId,omitempty" yaml:"operationId,omitempty"`
	Parameters  []*OAPIParameter          `json:"parameters,omitempty"  yaml:"parameters,omitempty"`
	RequestBody *OAPIRequestBody          `json:"requestBody,omitempty" yaml:"requestBody,omitempty"`
	Responses   map[string]OAPIResponse   `json:"responses"             yaml:"responses"` // Required
	Callbacks   map[string]OAPICallback   `json:"callbacks,omitempty"   yaml:"callbacks,omitempty"`
	Deprecated  bool                      `json:"deprecated,omitempty"  yaml:"deprecated,omitempty"`
	Security    []OAPISecurityRequirement `json:"security,omitempty"    yaml:"security,omitempty"`
	Servers     []Server                  `json:"servers,omitempty"     yaml:"servers,omitempty"`
	Summary     string                    `json:"summary,omitempty"     yaml:"summary,omitempty"`
	Tags        []string                  `json:"tags,omitempty"        yaml:"tags,omitempty"`
}

// AddParameter appends a parameter to the operation's parameter list.
func (o *OAPIOperation) AddParameter(p *OAPIParameter) {
	o.Parameters = append(o.Parameters, p)
}

// OAPICallback is a map of runtime expressions to path items, as specified by OpenAPI 3.0.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#callback-object
type OAPICallback map[string]*OAPIPathItem

// OAPIRequestBody is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#request-body-object
type OAPIRequestBody struct {
	Description string                    `json:"description,omitempty" yaml:"description,omitempty"`
	Required    bool                      `json:"required,omitempty"    yaml:"required,omitempty"`
	Content     map[string]*OAPIMediaType `json:"content"               yaml:"content"`
}

// OAPIMediaType is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#media-type-object
type OAPIMediaType struct {
	Schema   *OAPISchema             `json:"schema,omitempty"   yaml:"schema,omitempty"`
	Example  any                     `json:"example,omitempty"  yaml:"example,omitempty"`
	Examples map[string]OAPIExample  `json:"examples,omitempty" yaml:"examples,omitempty"`
	Encoding map[string]OAPIEncoding `json:"encoding,omitempty" yaml:"encoding,omitempty"`
}

// OAPIParameter is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#parameter-object
type OAPIParameter struct {
	AllowEmptyValue bool                      `json:"allowEmptyValue,omitempty" yaml:"allowEmptyValue,omitempty"`
	AllowReserved   bool                      `json:"allowReserved,omitempty"   yaml:"allowReserved,omitempty"`
	Deprecated      bool                      `json:"deprecated,omitempty"      yaml:"deprecated,omitempty"`
	Description     string                    `json:"description,omitempty"     yaml:"description,omitempty"`
	Example         any                       `json:"example,omitempty"         yaml:"example,omitempty"`
	Examples        map[string]OAPIExample    `json:"examples,omitempty"        yaml:"examples,omitempty"`
	Explode         *bool                     `json:"explode,omitempty"         yaml:"explode,omitempty"`
	In              string                    `json:"in,omitempty"              yaml:"in,omitempty"`
	Name            string                    `json:"name,omitempty"            yaml:"name,omitempty"`
	Required        bool                      `json:"required,omitempty"        yaml:"required,omitempty"`
	Schema          *OAPISchema               `json:"schema,omitempty"          yaml:"schema,omitempty"`
	Style           string                    `json:"style,omitempty"           yaml:"style,omitempty"`
	Content         map[string]*OAPIMediaType `json:"content,omitempty"         yaml:"content,omitempty"`
}

// OAPISchemaRef represents either a Schema or a $ref to a Schema.
// When serializing and both fields are set, Ref is preferred over Value.
type OAPISchemaRef struct {
	*OAPISchema `json:",inline,omitempty"`

	Ref string `json:"$ref,omitempty"`
}

// OAPISchema is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#schema-object
type OAPISchema struct {
	AdditionalProperties        *OAPISchemaRef         `multijson:"additionalProperties,omitempty" json:"-"                          yaml:"-"`
	AdditionalPropertiesAllowed *bool                  `multijson:"additionalProperties,omitempty" json:"-"                          yaml:"-"`
	AllOf                       []*OAPISchemaRef       `                                           json:"allOf,omitempty"            yaml:"allOf,omitempty"`
	AllowEmptyValue             bool                   `                                           json:"allowEmptyValue,omitempty"  yaml:"allowEmptyValue,omitempty"`
	AnyOf                       []*OAPISchemaRef       `                                           json:"anyOf,omitempty"            yaml:"anyOf,omitempty"`
	Default                     any                    `                                           json:"default,omitempty"          yaml:"default,omitempty"`
	Deprecated                  bool                   `                                           json:"deprecated,omitempty"       yaml:"deprecated,omitempty"`
	Description                 string                 `                                           json:"description,omitempty"      yaml:"description,omitempty"`
	Enum                        []any                  `                                           json:"enum,omitempty"             yaml:"enum,omitempty"`
	Example                     any                    `                                           json:"example,omitempty"          yaml:"example,omitempty"`
	ExclusiveMax                bool                   `                                           json:"exclusiveMaximum,omitempty" yaml:"exclusiveMaximum,omitempty"`
	ExclusiveMin                bool                   `                                           json:"exclusiveMinimum,omitempty" yaml:"exclusiveMinimum,omitempty"`
	Format                      string                 `                                           json:"format,omitempty"           yaml:"format,omitempty"`
	Items                       *OAPISchema            `                                           json:"items,omitempty"            yaml:"items,omitempty"`
	Max                         *float64               `                                           json:"maximum,omitempty"          yaml:"maximum,omitempty"`
	MaxItems                    *uint64                `                                           json:"maxItems,omitempty"         yaml:"maxItems,omitempty"`
	MaxLength                   *uint64                `                                           json:"maxLength,omitempty"        yaml:"maxLength,omitempty"`
	MaxProps                    *uint64                `                                           json:"maxProperties,omitempty"    yaml:"maxProperties,omitempty"`
	Min                         *float64               `                                           json:"minimum,omitempty"          yaml:"minimum,omitempty"`
	MinItems                    uint64                 `                                           json:"minItems,omitempty"         yaml:"minItems,omitempty"`
	MinLength                   uint64                 `                                           json:"minLength,omitempty"        yaml:"minLength,omitempty"`
	MinProps                    uint64                 `                                           json:"minProperties,omitempty"    yaml:"minProperties,omitempty"`
	MultipleOf                  *float64               `                                           json:"multipleOf,omitempty"       yaml:"multipleOf,omitempty"`
	Not                         *OAPISchemaRef         `                                           json:"not,omitempty"              yaml:"not,omitempty"`
	Nullable                    bool                   `                                           json:"nullable,omitempty"         yaml:"nullable,omitempty"`
	OneOf                       []*OAPISchemaRef       `                                           json:"oneOf,omitempty"            yaml:"oneOf,omitempty"`
	Pattern                     string                 `                                           json:"pattern,omitempty"          yaml:"pattern,omitempty"`
	Properties                  map[string]*OAPISchema `                                           json:"properties,omitempty"       yaml:"properties,omitempty"`
	ReadOnly                    bool                   `                                           json:"readOnly,omitempty"         yaml:"readOnly,omitempty"`
	Required                    []string               `                                           json:"required,omitempty"         yaml:"required,omitempty"`
	Title                       string                 `                                           json:"title,omitempty"            yaml:"title,omitempty"`
	Type                        string                 `                                           json:"type,omitempty"             yaml:"type,omitempty"`
	UniqueItems                 bool                   `                                           json:"uniqueItems,omitempty"      yaml:"uniqueItems,omitempty"`
	WriteOnly                   bool                   `                                           json:"writeOnly,omitempty"        yaml:"writeOnly,omitempty"`
}

// OAPIExample is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#example-object
type OAPIExample struct {
	Summary       string `json:"summary,omitempty"       yaml:"summary,omitempty"`
	Description   string `json:"description,omitempty"   yaml:"description,omitempty"`
	Value         any    `json:"value,omitempty"         yaml:"value,omitempty"`
	ExternalValue string `json:"externalValue,omitempty" yaml:"externalValue,omitempty"`
}

// OAPIEncoding is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#encoding-object
type OAPIEncoding struct {
	ContentType   string                    `json:"contentType,omitempty"   yaml:"contentType,omitempty"`
	Headers       map[string]*OAPIParameter `json:"headers,omitempty"       yaml:"headers,omitempty"`
	Style         string                    `json:"style,omitempty"         yaml:"style,omitempty"`
	Explode       *bool                     `json:"explode,omitempty"       yaml:"explode,omitempty"`
	AllowReserved bool                      `json:"allowReserved,omitempty" yaml:"allowReserved,omitempty"`
}

// OAPIResponse is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#response-object
type OAPIResponse struct {
	Content     map[string]*OAPIMediaType `json:"content,omitempty"     yaml:"content,omitempty"`
	Description string                    `json:"description,omitempty" yaml:"description,omitempty"`
	Headers     map[string]*OAPIParameter `json:"headers,omitempty"     yaml:"headers,omitempty"`
	// Links are not used yet
}

// OAPIInfo is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#info-object
type OAPIInfo struct {
	Description    string       `json:"description,omitempty"    yaml:"description,omitempty"`
	TermsOfService string       `json:"termsOfService,omitempty" yaml:"termsOfService,omitempty"`
	Contact        *OAPIContact `json:"contact,omitempty"        yaml:"contact,omitempty"`
	License        *OAPILicense `json:"license,omitempty"        yaml:"license,omitempty"`
	Title          string       `json:"title"                    yaml:"title"`   // Required
	Version        string       `json:"version"                  yaml:"version"` // Required
}

// OAPIContact is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#contact-object
type OAPIContact struct {
	Name  string `json:"name,omitempty"  yaml:"name,omitempty"`
	URL   string `json:"url,omitempty"   yaml:"url,omitempty"`
	Email string `json:"email,omitempty" yaml:"email,omitempty"`
}

// OAPILicense is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#license-object
type OAPILicense struct {
	Name string `json:"name"          yaml:"name"` // Required
	URL  string `json:"url,omitempty" yaml:"url,omitempty"`
}

// OAPISecurityRequirement is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#security-requirement-object
type OAPISecurityRequirement map[string][]string

// OAPIServer is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#server-object
type OAPIServer struct {
	URL         string                         `json:"url"                   yaml:"url"`
	Description string                         `json:"description,omitempty" yaml:"description,omitempty"`
	Variables   map[string]*OAPIServerVariable `json:"variables,omitempty"   yaml:"variables,omitempty"`
}

// OAPIServerVariable is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#server-variable-object
type OAPIServerVariable struct {
	Enum        []string `json:"enum,omitempty"        yaml:"enum,omitempty"`
	Default     string   `json:"default,omitempty"     yaml:"default,omitempty"`
	Description string   `json:"description,omitempty" yaml:"description,omitempty"`
}

// OAPITag is specified by OpenAPI/Swagger standard version 3.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#tag-object
type OAPITag struct {
	Name        string `json:"name,omitempty"        yaml:"name,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}
