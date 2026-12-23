package rest

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-http-utils/headers"
	yaml "github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/libopenapi/orderedmap"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/pkg/version"
)

// OpenAPI and Swagger URL paths.
const (
	// OpenAPISpecsPath is the URL path for serving the OpenAPI v3 specification.
	OpenAPISpecsPath = "/specs"
	SwaggerPath      = "/swagger"
)

// OpenAPISpecs renders the OpenAPI document of the routes registered, as
// /specs serves it, in loc, with apiVersion as its info.version and
// serverURL as its only server: cmd/specs writes it without serving it,
// for the Go client of pkg/api.
func (s *Server) OpenAPISpecs(loc i18n.Locale, apiVersion, serverURL string) ([]byte, error) {
	return s.openapi3GenerateSpecs(loc, apiVersion, serverURL)
}

func (s *Server) openapi3Handler(w http.ResponseWriter, r *http.Request) {
	if !s.specsEnabled.Load() {
		http.NotFound(w, r)
		return
	}
	loc := locale.Get(r.Context())
	key := string(loc.Code())

	s.specsMu.RLock()
	cached, ok := s.specsCache[key]
	s.specsMu.RUnlock()

	if !ok {
		specs, err := s.openapi3GenerateSpecs(loc, version.Full(), s.config.PublicURL)
		if err != nil {
			s.logger.Error("failed to generate OpenAPI specifications", zap.Error(err))
			s.SendError(r.Context(), w, resterrors.NewServer())
			return
		}

		s.specsMu.Lock()
		s.specsCache[key] = specs
		s.specsMu.Unlock()

		cached = specs
	}

	w.Header().Set(headers.ContentType, "text/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(cached); err != nil {
		s.logger.Warn("failed to send OpenAPI specifications", zap.Error(err))
	}
}

const (
	oapi3StringType  = "string"
	oapi3NumberType  = "number"
	oapi3IntegerType = "integer"
	oapi3UuidType    = "uuid"
	oapi3BooleanType = "boolean"
	oapi3ObjectType  = "object"
	oapi3ArrayType   = "array"
	oapi3Int32Type   = "int32"
	oapi3FloatType   = "float"
	oapi3DoubleType  = "double"
	oapi3ByteType    = "byte"

	/*
		oapi3ItemsType        = "items"
		oapi3BigIntType       = "bigint"
		oapi3DecimalType      = "decimal"
		oapi3BinaryType       = "binary"
		oapi3PasswordType     = "password"
		oapi3DateType         = "date"
		oapi3DateTimeType     = "date-time"
		oapi3TimeType         = "time"
		oapi3EmailType        = "email"
		oapi3HostnameType     = "hostname"
		oapi3Ipv4Type         = "ipv4"
		oapi3Ipv6Type         = "ipv6"
		oapi3UriType          = "uri"
		oapi3UriReferenceType = "uri-reference"
		oapi3AllOfType        = "allOf"
		oapi3AnyOfType        = "anyOf"
		oapi3OneOfType        = "oneOf"
	*/

)

// openapi3SchemaRegistry collects schemas for components/schemas and provides $ref proxies.
type openapi3SchemaRegistry struct {
	schemas *orderedmap.Map[string, *base.SchemaProxy]
	// messages holds the untranslated description of each response the generator built, so that
	// component names come from the same English text in every locale.
	messages map[*v3.Response]string
	// paginated tells whether a route of the document is paginated, so the pagination headers are defined.
	paginated bool
}

// Openapi3Field holds a reflected field value and its struct metadata.
type Openapi3Field struct {
	Value       reflect.Value
	StructField reflect.StructField
}

// Openapi3FlatFields recursively flattens embedded struct fields, deduplicating
// fields that are shadowed by an outer struct (the outermost definition wins).
func Openapi3FlatFields(v reflect.Value) []Openapi3Field {
	var fields []Openapi3Field
	for i := range v.Type().NumField() {
		sf := v.Type().Field(i)
		if sf.Anonymous {
			embedded := v.Field(i)
			if embedded.Kind() == reflect.Pointer {
				if embedded.IsNil() {
					embedded = reflect.New(embedded.Type().Elem())
				}
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				fields = append(fields, Openapi3FlatFields(embedded)...)
				continue
			}
		}
		fields = append(fields, Openapi3Field{Value: v.Field(i), StructField: sf})
	}

	// Deduplicate: when an outer struct shadows an embedded field,
	// keep only the outermost (last) occurrence.
	seen := make(map[string]int, len(fields))
	deduped := make([]Openapi3Field, 0, len(fields))
	for _, f := range fields {
		name := f.StructField.Name
		if idx, ok := seen[name]; ok {
			deduped[idx] = f
		} else {
			seen[name] = len(deduped)
			deduped = append(deduped, f)
		}
	}
	return deduped
}

// Security scheme names and the packages declaring their auth embed types.
const (
	oapi3SchemeUser           = "authentifiedUser"
	oapi3SchemeInstanceAdmin  = "authentifiedInstanceAdmin"
	oapi3SchemeWorkspaceAdmin = "authentifiedWorkspaceAdmin"
	oapi3SchemeWorkspaceUser  = "authentifiedWorkspaceUser"
	oapi3SchemeSaaS           = "saasToken"
	oapi3SchemeIntegration    = "integrationToken"

	oapi3AuthPkgPath      = "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	oapi3WorkspacePkgPath = "busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	oapi3SaaSPkgPath      = "busypeople.tech/server/internal/pkg/rest/middlewares/saas"
)

// authSecuritySchemes maps auth embed type names to their security scheme name and package path.
var authSecuritySchemes = map[string]struct {
	scheme  string
	pkgPath string
}{
	"AuthenticatedUser": {
		oapi3SchemeUser,
		oapi3AuthPkgPath,
	},
	"AuthenticatedInstanceAdmin": {
		oapi3SchemeInstanceAdmin,
		oapi3AuthPkgPath,
	},
	"AuthenticatedWorkspaceAdmin": {
		oapi3SchemeWorkspaceAdmin,
		oapi3WorkspacePkgPath,
	},
	"AuthenticatedWorkspaceUser": {
		oapi3SchemeWorkspaceUser,
		oapi3WorkspacePkgPath,
	},
	"AuthenticatedSaaS": {
		oapi3SchemeSaaS,
		oapi3SaaSPkgPath,
	},
}

// Openapi3DetectAuthEmbed checks if input embeds an auth type and returns the matching security scheme name.
func Openapi3DetectAuthEmbed(input any) string {
	v := reflect.ValueOf(input)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return ""
	}
	for f := range v.Type().Fields() {
		if !f.Anonymous {
			continue
		}
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if entry, ok := authSecuritySchemes[ft.Name()]; ok && ft.PkgPath() == entry.pkgPath {
			return entry.scheme
		}
	}
	return ""
}

// Openapi3CleanPath strips gorilla/mux regex patterns from path parameters.
// e.g. "/users/{id}/names/{workspace:.*}" → "/users/{id}/names/{workspace}".
func Openapi3CleanPath(path string) string {
	return regexp.MustCompile(`\{(\w+):[^}]+\}`).ReplaceAllString(path, "{$1}")
}

// Openapi3PathParamPatterns extracts regex patterns from gorilla/mux path parameters.
// e.g. "/users/{id}/names/{workspace:.*}" → {"workspace": ".*"}.
func Openapi3PathParamPatterns(path string) map[string]string {
	re := regexp.MustCompile(`\{(\w+):([^}]+)\}`)
	matches := re.FindAllStringSubmatch(path, -1)
	if len(matches) == 0 {
		return nil
	}
	patterns := make(map[string]string, len(matches))
	for _, m := range matches {
		patterns[m[1]] = m[2]
	}
	return patterns
}

func openapi3NewSchemaRegistry() *openapi3SchemaRegistry {
	return &openapi3SchemaRegistry{
		schemas:  orderedmap.New[string, *base.SchemaProxy](),
		messages: make(map[*v3.Response]string),
	}
}

// openapi3RegisterSchema registers a schema under the given package and type name (if not already present)
// and returns a $ref SchemaProxy pointing to it. The schema key is pkgName + typeName.
func (reg *openapi3SchemaRegistry) openapi3RegisterSchema(
	pkgName, typeName string,
	schema *base.Schema,
) *base.SchemaProxy {
	name := pkgName + typeName
	if _, ok := reg.schemas.Get(name); !ok {
		reg.schemas.Set(name, base.CreateSchemaProxy(schema))
	}
	return base.CreateSchemaProxyRef("#/components/schemas/" + name)
}

func (s *Server) openapi3GenerateSpecs(loc i18n.Locale, apiVersion, serverURL string) ([]byte, error) {
	reg := openapi3NewSchemaRegistry()

	doc := &v3.Document{
		Version: "3.0.3",
		Info: &base.Info{
			Title:       "BusyPeople API",
			Version:     apiVersion,
			Description: s.openapi3InfoDescription(loc),
		},
		Servers: []*v3.Server{
			{
				URL: serverURL,
			},
		},
		Tags: s.openapi3TagList(),
	}

	paths, err := s.openapi3Paths(reg, loc)
	if err != nil {
		return nil, err
	}
	doc.Paths = paths
	shared := openapi3ShareErrorResponses(reg, paths)
	sharedParams := openapi3ShareParameters(paths)
	doc.Security = openapi3DefaultSecurity(paths)
	doc.Extensions = s.openapi3RootExtensions()

	secSchemes := orderedmap.New[string, *v3.SecurityScheme]()
	for _, sec := range []struct {
		name        string
		description string
	}{
		{oapi3SchemeUser, loc.GetD(route.SPECS_DOC_DOMAIN, "Requires an authenticated user session")},
		{oapi3SchemeWorkspaceUser, loc.GetD(route.SPECS_DOC_DOMAIN, "Requires an authenticated workspace member session")},
		{oapi3SchemeWorkspaceAdmin, loc.GetD(route.SPECS_DOC_DOMAIN, "Requires an authenticated workspace administrator session")},
		{oapi3SchemeInstanceAdmin, loc.GetD(route.SPECS_DOC_DOMAIN, "Requires an authenticated instance administrator session")},
	} {
		secSchemes.Set(sec.name, &v3.SecurityScheme{
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  sec.description,
		})
	}
	secSchemes.Set(oapi3SchemeIntegration, &v3.SecurityScheme{
		Type:   "http",
		Scheme: "bearer",
		Description: loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"An integration's access token (OAuth client credentials at /oauth/{workspace}/token, valid an hour), sent as a bearer token in place of a session: the request runs as the integration's bot, in the token's workspace (no workspace header needed; one naming another workspace is refused). Only the operations with an x-integration-scope extension accept it, when the token holds that scope (* for any token); every other operation answers it 403 IntegrationScope.",
		),
	})
	secSchemes.Set(oapi3SchemeSaaS, &v3.SecurityScheme{
		Type: "apiKey",
		In:   "header",
		Name: "X-Saas-Token",
		Description: loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Requires a token of the SaaS managing the instance: an EdDSA JWT signed by one of the keys of the saas.public_keys setting, for this instance (aud), expiring within a minute (exp), with an id never used before (jti)",
		),
	})
	doc.Components = &v3.Components{
		Schemas:         reg.schemas,
		Responses:       shared,
		Parameters:      sharedParams,
		Headers:         openapi3ComponentHeaders(reg),
		SecuritySchemes: secSchemes,
	}

	return doc.Render()
}

// openapi3InfoDescription is the description of the document. When rate limiting is enabled, it describes the
// rate-limit headers once, as no response can declare them all: the responses do not carry them.
func (s *Server) openapi3InfoDescription(loc i18n.Locale) string {
	description := "BusyPeople.app server API"
	if !s.config.RateLimit.Enabled {
		return description
	}
	return description + "\n\n" + loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"Rate-limited responses carry X-Ratelimit-Limit (requests allowed per minute), X-Ratelimit-Remaining and X-Ratelimit-Reset (Unix time the window resets); limits per route are in the x-ratelimit-anonymous / x-ratelimit-authenticated extensions, defaults at the spec root.",
	)
}

// openapi3ComponentHeaders defines the pagination headers when a route is paginated, for the responses that
// reference them.
func openapi3ComponentHeaders(reg *openapi3SchemaRegistry) *orderedmap.Map[string, *v3.Header] {
	if !reg.paginated {
		return nil
	}
	return openapi3PaginationHeaders()
}

// openapi3RootExtensions holds the per-route defaults of the document: the operations carry an extension only
// when their value differs from them. The rate-limit defaults apply to every operation for the authenticated
// limit, and to the operations without authentication for the anonymous limit.
func (s *Server) openapi3RootExtensions() *orderedmap.Map[string, *yaml.Node] {
	extensions := orderedmap.New[string, *yaml.Node]()
	extensions.Set("x-timeout", openapi3YAMLScalarNode(s.config.Timeout.Default.String()))
	if s.config.RateLimit.Enabled {
		extensions.Set("x-ratelimit-anonymous", openapi3YAMLScalarNode(
			strconv.FormatUint(uint64(s.config.RateLimit.Anonymous), 10),
		))
		extensions.Set("x-ratelimit-authenticated", openapi3YAMLScalarNode(
			strconv.FormatUint(uint64(s.config.RateLimit.Authenticated), 10),
		))
	}
	return extensions
}

func (s *Server) openapi3TagList() []*base.Tag {
	list := make([]string, 0, len(s.routes))
	for _, r := range s.routes {
		if !r.HiddenFromSpecs && r.Tag != "" && !slices.Contains(list, r.Tag) {
			list = append(list, r.Tag)
		}
	}

	slices.Sort(list)
	tags := make([]*base.Tag, len(list))
	for i := range list {
		tags[i] = &base.Tag{Name: list[i]}
	}
	return tags
}

func (s *Server) openapi3Paths(reg *openapi3SchemaRegistry, loc i18n.Locale) (*v3.Paths, error) {
	pathItems := orderedmap.New[string, *v3.PathItem]()
	for _, r := range s.routes {
		if r.HiddenFromSpecs {
			continue
		}
		if err := s.openapi3Path(reg, r, pathItems, loc); err != nil {
			return nil, fmt.Errorf("failed to generate specs for route [%s %s]: %w", r.Method, r.Path, err)
		}
	}
	return &v3.Paths{PathItems: pathItems}, nil
}

func (s *Server) openapi3Path(
	reg *openapi3SchemaRegistry,
	specs route.Options,
	paths *orderedmap.Map[string, *v3.PathItem],
	loc i18n.Locale,
) error {
	cleanPath := Openapi3CleanPath(specs.Path)
	item, ok := paths.Get(cleanPath)
	if !ok {
		item = &v3.PathItem{}
		paths.Set(cleanPath, item)
	}
	operation, err := s.openapi3PathOperation(reg, specs, loc)
	if err != nil {
		return err
	}
	switch specs.Method {
	case http.MethodConnect:
		return errors.New("openapi does not have CONNECT support")
	case http.MethodDelete:
		item.Delete = operation
	case http.MethodGet:
		item.Get = operation
	case http.MethodHead:
		item.Head = operation
	case http.MethodPatch:
		item.Patch = operation
	case http.MethodPost:
		item.Post = operation
	case http.MethodPut:
		item.Put = operation
	case http.MethodTrace:
		item.Trace = operation
	}
	return nil
}

func (s *Server) openapi3PathOperation(
	reg *openapi3SchemaRegistry,
	specs route.Options,
	loc i18n.Locale,
) (*v3.Operation, error) {
	params, err := s.openapi3PathOperationParameters(specs)
	if err != nil {
		return nil, fmt.Errorf("failed to generate route parameters: %w", err)
	}
	body, err := s.openapi3PathOperationBody(reg, specs, loc)
	if err != nil {
		return nil, fmt.Errorf("failed to generate route request body: %w", err)
	}
	responses, err := s.openapi3PathResponses(reg, specs, loc)
	if err != nil {
		return nil, fmt.Errorf("failed to generate route responses: %w", err)
	}

	op := &v3.Operation{
		Description: loc.GetD(route.SPECS_DOC_DOMAIN, specs.Description),
		OperationId: specs.Name,
		Summary:     loc.GetD(route.SPECS_DOC_DOMAIN, specs.Summary),
		Parameters:  params,
		RequestBody: body,
		Responses:   responses,
	}
	if specs.Deprecated {
		op.Deprecated = &specs.Deprecated
	}
	if specs.Tag != "" {
		op.Tags = []string{specs.Tag}
	}
	if scheme := Openapi3DetectAuthEmbed(specs.Input); scheme != "" {
		reqs := orderedmap.New[string, []string]()
		reqs.Set(scheme, []string{})
		op.Security = []*base.SecurityRequirement{
			{Requirements: reqs},
		}
		if errForbidden := s.openapi3MaybeAdd403(reg, op, loc); errForbidden != nil {
			return nil, errForbidden
		}
	}
	s.openapi3AddOperationExtensions(reg, op, specs, loc)
	openapi3AddIntegrationScope(op, specs, loc)
	openapi3SortResponses(op)
	return op, nil
}

// openapi3AddIntegrationScope tells which integration tokens an operation
// accepts: the x-integration-scope extension (a scope, or * for any
// integration) and a line of its description. An operation without one
// refuses them.
func openapi3AddIntegrationScope(op *v3.Operation, specs route.Options, loc i18n.Locale) {
	if specs.Scope == "" {
		return
	}
	if op.Extensions == nil {
		op.Extensions = orderedmap.New[string, *yaml.Node]()
	}
	op.Extensions.Set("x-integration-scope", openapi3YAMLScalarNode(string(specs.Scope)))
	line := loc.GetD(route.SPECS_DOC_DOMAIN, "Integrations: open to every integration token, whatever its scopes.")
	if specs.Scope != route.ScopeAnyIntegration {
		line = loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Integrations: open to the integration tokens holding the %s scope (a write scope includes its read scope).",
			string(specs.Scope),
		)
	}
	if op.Description == "" {
		op.Description = line
		return
	}
	op.Description += "\n\n" + line
}

func (s *Server) openapi3MaybeAdd403(
	reg *openapi3SchemaRegistry,
	op *v3.Operation,
	loc i18n.Locale,
) error {
	if op.Responses == nil || op.Responses.Codes == nil {
		return nil
	}
	if _, has := op.Responses.Codes.Get("403"); has {
		return nil
	}
	resp, err := s.openapi3PathResponse(reg, route.ResponseDescriptor{
		Schema:      &resterrors.Error{},
		Description: loc.GetC(resterrors.REST_ERRORS_CONTEXT, "Forbidden action"),
	}, loc)
	if err != nil {
		return fmt.Errorf("failed to generate 403 response: %w", err)
	}
	op.Responses.Codes.Set("403", resp)
	return nil
}

func (s *Server) openapi3AddOperationExtensions(
	reg *openapi3SchemaRegistry,
	op *v3.Operation,
	specs route.Options,
	loc i18n.Locale,
) {
	extensions := orderedmap.New[string, *yaml.Node]()

	// Timeout extension, only when the route differs from the document default.
	routeTimeout := s.config.Timeout.Default
	if specs.Timeout != 0 {
		routeTimeout = specs.Timeout
	}
	if routeTimeout != s.config.Timeout.Default {
		extensions.Set("x-timeout", openapi3YAMLScalarNode(routeTimeout.String()))
	}

	// Rate limit extensions and 429.
	if s.config.RateLimit.Enabled {
		s.openapi3AddRatelimitExtensions(reg, op, specs, loc, extensions)
	}

	// Timeout responses (always active).
	s.openapi3MaybeAdd408(reg, op, loc)
	s.openapi3MaybeAdd503(reg, op, loc)

	op.Extensions = extensions
}

func (s *Server) openapi3AddRatelimitExtensions(
	reg *openapi3SchemaRegistry,
	op *v3.Operation,
	specs route.Options,
	loc i18n.Locale,
	extensions *orderedmap.Map[string, *yaml.Node],
) {
	isAuth := Openapi3DetectAuthEmbed(specs.Input) != ""
	rlAnonymous := s.config.RateLimit.Anonymous
	rlAuthenticated := s.config.RateLimit.Authenticated

	if specs.RatelimitAnonymous != 0 {
		rlAnonymous = specs.RatelimitAnonymous
	}
	if specs.RatelimitAuthenticated != 0 {
		rlAuthenticated = specs.RatelimitAuthenticated
	}

	// The anonymous limit applies to the operations without authentication, the authenticated limit to all of
	// them. An extension is only written when the route differs from the document default, or disables the limit.
	anonymous := !isAuth && !specs.RatelimitAnonymousDisabled
	authenticated := !specs.RatelimitAuthenticatedDisabled
	switch {
	case !isAuth && specs.RatelimitAnonymousDisabled:
		extensions.Set("x-ratelimit-anonymous", openapi3YAMLScalarNode(openapi3RatelimitDisabled))
	case anonymous && rlAnonymous != s.config.RateLimit.Anonymous:
		extensions.Set("x-ratelimit-anonymous", openapi3YAMLScalarNode(
			strconv.FormatUint(uint64(rlAnonymous), 10),
		))
	}
	switch {
	case specs.RatelimitAuthenticatedDisabled:
		extensions.Set("x-ratelimit-authenticated", openapi3YAMLScalarNode(openapi3RatelimitDisabled))
	case rlAuthenticated != s.config.RateLimit.Authenticated:
		extensions.Set("x-ratelimit-authenticated", openapi3YAMLScalarNode(
			strconv.FormatUint(uint64(rlAuthenticated), 10),
		))
	}

	if anonymous || authenticated {
		s.openapi3MaybeAdd429(reg, op, loc)
	}
}

// openapi3RatelimitDisabled is the value of a rate-limit extension on an operation that turns that limit off,
// where the document default would otherwise apply.
const openapi3RatelimitDisabled = "disabled"

// oapi3ErrorSchemaRef is the $ref of the schema every error response carries (resterrors.Error).
const oapi3ErrorSchemaRef = "#/components/schemas/resterrorsError"

// oapi3ServerHeaderPrefix is the prefix of the server's own headers, left out of the names of their components.
const oapi3ServerHeaderPrefix = "x-busypeople-"

// openapi3IdentifierPrefix starts the description of the parameters that are named after what they identify.
const openapi3IdentifierPrefix = "identifier of the "

// openapi3DefaultErrorTexts are the descriptions the server gives to the error responses it adds itself, for each
// status code (see the router and the rate-limit, timeout and pagination options). A code with several shared
// responses keeps its plain component name for the one with its default description.
var openapi3DefaultErrorTexts = map[string]string{
	"400": "Request is invalid",
	"403": "Forbidden action",
	"408": "Request timed out while reading",
	"416": "requested range is not satisfiable",
	"422": "Request parameters are invalid",
	"429": "Too many requests",
	"500": "A server error occurred",
	"503": "Server timed out while generating the response",
}

// openapi3ErrorResponseKey tells error responses apart: two responses with the same key are identical.
// The description is the English text of the response, the one component names are built from.
type openapi3ErrorResponseKey struct {
	code        string
	description string
	headers     string
}

// openapi3ErrorResponseKeyOf returns the key of an error response, or false when the response
// cannot be shared: it has links, a body other than the error schema, or a header that is not
// a reference to components/headers.
func (reg *openapi3SchemaRegistry) openapi3ErrorResponseKeyOf(
	code string,
	resp *v3.Response,
) (openapi3ErrorResponseKey, bool) {
	if resp.IsReference() || resp.Links != nil || resp.Content == nil || resp.Content.Len() != 1 {
		return openapi3ErrorResponseKey{}, false
	}
	media, ok := resp.Content.Get("application/json")
	if !ok || media.Schema == nil || media.Schema.GetReference() != oapi3ErrorSchemaRef {
		return openapi3ErrorResponseKey{}, false
	}
	var headers []string
	if resp.Headers != nil {
		for name, hdr := range resp.Headers.FromOldest() {
			if !hdr.IsReference() {
				return openapi3ErrorResponseKey{}, false
			}
			headers = append(headers, name+"="+hdr.Reference)
		}
	}
	slices.Sort(headers)
	return openapi3ErrorResponseKey{
		code:        code,
		description: reg.openapi3ResponseMessage(resp),
		headers:     strings.Join(headers, ";"),
	}, true
}

// openapi3ResponseMessage returns the untranslated description of a response the generator built.
func (reg *openapi3SchemaRegistry) openapi3ResponseMessage(resp *v3.Response) string {
	if msg, ok := reg.messages[resp]; ok {
		return msg
	}
	return resp.Description
}

// openapi3ShareErrorResponses moves each error response that is identical across operations
// to components/responses, and points its uses at it with a $ref. A response used by a single
// operation stays inline. It returns nil when nothing is shared.
func openapi3ShareErrorResponses(reg *openapi3SchemaRegistry, paths *v3.Paths) *orderedmap.Map[string, *v3.Response] {
	uses, templates := openapi3CollectErrorResponses(reg, paths)
	counts := make(map[openapi3ErrorResponseKey]int, len(templates))
	for _, u := range uses {
		counts[u.key]++
	}
	named := openapi3NameSharedErrorResponses(counts)
	if len(named) == 0 {
		return nil
	}

	components := orderedmap.New[string, *v3.Response]()
	names := make(map[openapi3ErrorResponseKey]string, len(named))
	for _, n := range named {
		names[n.key] = n.name
		components.Set(n.name, templates[n.key])
	}
	for _, u := range uses {
		if name, shared := names[u.key]; shared {
			u.codes.Set(u.code, &v3.Response{Reference: "#/components/responses/" + name})
		}
	}
	return components
}

// openapi3ErrorUse is one error response of an operation, found under its status code.
type openapi3ErrorUse struct {
	codes *orderedmap.Map[string, *v3.Response]
	code  string
	key   openapi3ErrorResponseKey
}

// openapi3CollectErrorResponses lists the shareable error responses of the paths, and one template
// response per key to build its component from.
func openapi3CollectErrorResponses(
	reg *openapi3SchemaRegistry,
	paths *v3.Paths,
) ([]openapi3ErrorUse, map[openapi3ErrorResponseKey]*v3.Response) {
	var uses []openapi3ErrorUse
	templates := make(map[openapi3ErrorResponseKey]*v3.Response)
	for pair := paths.PathItems.Oldest(); pair != nil; pair = pair.Next() {
		for _, op := range openapi3PathOperations(pair.Value) {
			if op.Responses == nil || op.Responses.Codes == nil {
				continue
			}
			for rp := op.Responses.Codes.Oldest(); rp != nil; rp = rp.Next() {
				key, ok := reg.openapi3ErrorResponseKeyOf(rp.Key, rp.Value)
				if !ok {
					continue
				}
				uses = append(uses, openapi3ErrorUse{codes: op.Responses.Codes, code: rp.Key, key: key})
				if _, seen := templates[key]; !seen {
					templates[key] = &v3.Response{
						Description: rp.Value.Description,
						Content:     rp.Value.Content,
						Headers:     rp.Value.Headers,
					}
				}
			}
		}
	}
	return uses, templates
}

// openapi3NamedErrorResponse is a shared error response with its component name.
type openapi3NamedErrorResponse struct {
	key  openapi3ErrorResponseKey
	name string
}

// openapi3NameSharedErrorResponses names the keys used by at least two operations, in key order.
// A name is error<code> when the code has a single shared response, or when its response is the most used one with
// the server's default text and no header. Otherwise it is error<code> with the CamelCase words of the description,
// when it differs from the default text, and Paginated for the pagination headers. Names that are still shared get a
// short hash of their response appended.
func openapi3NameSharedErrorResponses(counts map[openapi3ErrorResponseKey]int) []openapi3NamedErrorResponse {
	var keys []openapi3ErrorResponseKey
	for key, n := range counts {
		if n >= 2 {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b openapi3ErrorResponseKey) int {
		return cmp.Or(
			cmp.Compare(a.code, b.code),
			cmp.Compare(a.description, b.description),
			cmp.Compare(a.headers, b.headers),
		)
	})

	plain := openapi3PlainErrorResponses(keys, counts)
	names := make([]string, len(keys))
	taken := make(map[string]int, len(keys))
	for i, key := range keys {
		names[i] = openapi3ErrorResponseName(key, plain[key])
		taken[names[i]]++
	}

	named := make([]openapi3NamedErrorResponse, 0, len(keys))
	for i, key := range keys {
		name := names[i]
		if taken[name] > 1 {
			name += openapi3Hash(key.description, key.headers)
		}
		named = append(named, openapi3NamedErrorResponse{key: key, name: name})
	}
	return named
}

// openapi3PlainErrorResponses tells which shared responses keep the plain name error<code>. A code with a single
// shared response does. Otherwise, of the responses with the server's default description for the code and no
// header, the most used one does.
func openapi3PlainErrorResponses(
	keys []openapi3ErrorResponseKey,
	counts map[openapi3ErrorResponseKey]int,
) map[openapi3ErrorResponseKey]bool {
	variants := make(map[string][]openapi3ErrorResponseKey)
	for _, key := range keys {
		variants[key.code] = append(variants[key.code], key)
	}
	plain := make(map[openapi3ErrorResponseKey]bool, len(keys))
	for code, group := range variants {
		if len(group) == 1 {
			plain[group[0]] = true
			continue
		}
		def := openapi3DefaultErrorTexts[code]
		var best openapi3ErrorResponseKey
		found := false
		for _, key := range group {
			if def != "" && key.description == def && key.headers == "" && (!found || counts[key] > counts[best]) {
				best, found = key, true
			}
		}
		if found {
			plain[best] = true
		}
	}
	return plain
}

// openapi3ErrorResponseName is the name of a shared response before its collisions are resolved: the plain
// error<code>, or error<code> followed by the CamelCase words of its description when the description differs
// from the server's default for the code, and by Paginated when it carries the pagination headers. A response with
// neither gets a hash.
func openapi3ErrorResponseName(key openapi3ErrorResponseKey, plain bool) string {
	name := "error" + key.code
	if plain {
		return name
	}
	suffix := ""
	if key.description != openapi3DefaultErrorTexts[key.code] {
		suffix = openapi3CamelCase(key.description)
	}
	if strings.Contains(key.headers, "Content-Range=") {
		suffix += "Paginated"
	}
	if suffix == "" {
		suffix = openapi3Hash(key.description, key.headers)
	}
	return name + suffix
}

// openapi3CamelCase joins the words of s, each starting with an upper-case letter. Only ASCII letters and
// digits are kept: any other character ends a word.
func openapi3CamelCase(s string) string {
	var b strings.Builder
	upper := true
	for i := range len(s) {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z':
			if upper {
				c -= 'a' - 'A'
			}
			b.WriteByte(c)
			upper = false
		case 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
			b.WriteByte(c)
			upper = false
		default:
			upper = true
		}
	}
	return b.String()
}

// openapi3Hash is a short hash of the given parts, the same in every run, for names that must stay unique.
func openapi3Hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:4])
}

// openapi3PathOperations lists the operations of a path item.
func openapi3PathOperations(item *v3.PathItem) []*v3.Operation {
	ops := []*v3.Operation{item.Get, item.Put, item.Post, item.Delete, item.Options, item.Head, item.Patch, item.Trace}
	return slices.DeleteFunc(ops, func(op *v3.Operation) bool { return op == nil })
}

// openapi3AllOperations lists the operations of every path.
func openapi3AllOperations(paths *v3.Paths) []*v3.Operation {
	var ops []*v3.Operation
	for pair := paths.PathItems.Oldest(); pair != nil; pair = pair.Next() {
		ops = append(ops, openapi3PathOperations(pair.Value)...)
	}
	return ops
}

// openapi3DefaultSecurity sets the security requirement most operations use as the document default. The operations
// using it inherit it, the ones with another requirement keep their own, and the ones without any carry an empty
// requirement so that they do not inherit the default. It returns nil when no operation requires a scheme.
func openapi3DefaultSecurity(paths *v3.Paths) []*base.SecurityRequirement {
	ops := openapi3AllOperations(paths)
	counts := make(map[string]int)
	for _, op := range ops {
		if scheme := openapi3OperationScheme(op.Security); scheme != "" {
			counts[scheme]++
		}
	}
	defaultScheme := ""
	for scheme, n := range counts {
		if defaultScheme == "" || n > counts[defaultScheme] || n == counts[defaultScheme] && scheme < defaultScheme {
			defaultScheme = scheme
		}
	}
	if defaultScheme == "" {
		return nil
	}

	for _, op := range ops {
		switch {
		case op.Security == nil:
			op.Security = []*base.SecurityRequirement{}
		case openapi3OperationScheme(op.Security) == defaultScheme:
			op.Security = nil
		}
	}

	reqs := orderedmap.New[string, []string]()
	reqs.Set(defaultScheme, []string{})
	return []*base.SecurityRequirement{{Requirements: reqs}}
}

// openapi3OperationScheme returns the security scheme of a security requirement made of one scheme, or "".
func openapi3OperationScheme(security []*base.SecurityRequirement) string {
	if len(security) != 1 || orderedmap.Len(security[0].Requirements) != 1 {
		return ""
	}
	for name := range security[0].Requirements.KeysFromOldest() {
		return name
	}
	return ""
}

// openapi3ParameterUse is a parameter of an operation, by its position in the operation.
type openapi3ParameterUse struct {
	op  *v3.Operation
	idx int
	sig string
}

// openapi3ShareParameters moves each parameter defined identically by at least two operations to
// components/parameters, and points its uses at it with a $ref. A parameter is identical when its rendered
// definition is: name, location, description, required and schema. It returns nil when nothing is shared.
func openapi3ShareParameters(paths *v3.Paths) *orderedmap.Map[string, *v3.Parameter] {
	uses, counts, templates := openapi3CollectParameters(paths)
	var sigs []string
	for sig, n := range counts {
		if n >= 2 {
			sigs = append(sigs, sig)
		}
	}
	if len(sigs) == 0 {
		return nil
	}
	slices.Sort(sigs)
	names := openapi3ParameterNames(sigs, counts, templates)

	for _, u := range uses {
		if name, shared := names[u.sig]; shared {
			u.op.Parameters[u.idx] = &v3.Parameter{Reference: "#/components/parameters/" + name}
		}
	}

	ordered := slices.SortedFunc(slices.Values(sigs), func(a, b string) int {
		return cmp.Compare(names[a], names[b])
	})
	components := orderedmap.New[string, *v3.Parameter]()
	for _, sig := range ordered {
		components.Set(names[sig], templates[sig])
	}
	return components
}

// openapi3CollectParameters lists the parameters of the operations with their rendered definition, how many
// operations define each one, and one template parameter per definition.
func openapi3CollectParameters(paths *v3.Paths) ([]openapi3ParameterUse, map[string]int, map[string]*v3.Parameter) {
	var uses []openapi3ParameterUse
	counts := make(map[string]int)
	templates := make(map[string]*v3.Parameter)
	for _, op := range openapi3AllOperations(paths) {
		for i, param := range op.Parameters {
			def, err := param.Render()
			if err != nil {
				continue
			}
			sig := string(def)
			uses = append(uses, openapi3ParameterUse{op: op, idx: i, sig: sig})
			counts[sig]++
			if _, seen := templates[sig]; !seen {
				templates[sig] = param
			}
		}
	}
	return uses, counts, templates
}

// openapi3ParameterNames names the shared parameter definitions. A parameter is named after its name and location.
// When several definitions share that name, a parameter described as "Identifier of the <words>" is named after
// those words and Id (ChatIdPath), and the others, except the most used one, are named after their description.
// Identifiers whose words are the same are named after their whole description. Names that are still shared get a
// hash of their definition.
func openapi3ParameterNames(
	sigs []string,
	counts map[string]int,
	templates map[string]*v3.Parameter,
) map[string]string {
	bases := make(map[string]int, len(sigs))
	winners := make(map[string]string, len(sigs))
	for _, sig := range sigs {
		base := openapi3ParameterBaseName(templates[sig])
		bases[base]++
		if w, ok := winners[base]; !ok || counts[sig] > counts[w] {
			winners[base] = sig
		}
	}
	names := make(map[string]string, len(sigs))
	for _, sig := range sigs {
		param := templates[sig]
		name := openapi3ParameterBaseName(param)
		if bases[name] > 1 {
			name = openapi3CollidingParameterName(name, param, templates[winners[name]], winners[name] == sig)
		}
		names[sig] = name
	}
	taken := openapi3CountNames(names)
	for _, sig := range sigs {
		if taken[names[sig]] > 1 {
			names[sig] = openapi3WholeIdentifierName(names[sig], templates[sig])
		}
	}
	taken = openapi3CountNames(names)
	for _, sig := range sigs {
		if taken[names[sig]] > 1 {
			names[sig] += openapi3Hash(sig)
		}
	}
	return names
}

// openapi3CountNames counts the definitions that have each name.
func openapi3CountNames(names map[string]string) map[string]int {
	taken := make(map[string]int, len(names))
	for _, name := range names {
		taken[name]++
	}
	return taken
}

// openapi3WholeIdentifierName names an identifier after its whole description, for the ones that are the same once
// cut: "Identifier of the event, series or changed occurrence" gives EventSeriesOrChangedOccurrenceIdPath, next to
// EventIdPath. It returns name for a parameter that is not described as an identifier.
func openapi3WholeIdentifierName(name string, param *v3.Parameter) string {
	if openapi3IdentifierWords(param.Description) == "" {
		return name
	}
	return openapi3CamelCase(
		param.Description[len(openapi3IdentifierPrefix):],
	) + "Id" + openapi3ParameterInSuffix(
		param.In,
	)
}

// openapi3CollidingParameterName names a parameter whose base name other definitions share: the
// optional form of the most used one gets an `Optional` suffix, an identifier is named after what it
// identifies, and any other definition but the most used one after its description.
func openapi3CollidingParameterName(base string, param, winner *v3.Parameter, isWinner bool) string {
	switch {
	case openapi3OptionalVariant(param, winner):
		return base + "Optional"
	case openapi3IdentifierWords(param.Description) != "":
		return openapi3CamelCase(
			openapi3IdentifierWords(param.Description),
		) + "Id" + openapi3ParameterInSuffix(
			param.In,
		)
	case !isWinner:
		if described := openapi3CamelCase(param.Description); described != "" {
			return described + openapi3ParameterInSuffix(param.In)
		}
	}
	return base
}

// openapi3OptionalVariant tells whether param is the optional form of winner: the same parameter, not
// required where winner is.
func openapi3OptionalVariant(param, winner *v3.Parameter) bool {
	if param == winner || winner == nil || (param.Required != nil && *param.Required) {
		return false
	}
	if winner.Required == nil || !*winner.Required {
		return false
	}
	return param.Name == winner.Name && param.In == winner.In && param.Description == winner.Description
}

// openapi3ParameterBaseName names a parameter after its name without the server's header prefix, and its
// location: WorkspaceHeader for x-busypeople-workspace, ProjectIdPath for the project_id path parameter.
func openapi3ParameterBaseName(param *v3.Parameter) string {
	name := param.Name
	if strings.HasPrefix(strings.ToLower(name), oapi3ServerHeaderPrefix) {
		name = name[len(oapi3ServerHeaderPrefix):]
	}
	return openapi3CamelCase(name) + openapi3ParameterInSuffix(param.In)
}

// openapi3IdentifierWords returns the words of a description of the form "Identifier of the <words>" (matched
// case-insensitively), cut at the first character that is neither a letter nor a space: "Identifier of the chat"
// gives "chat", "Identifier of the background (its file)" gives "background ". It returns "" for another description.
func openapi3IdentifierWords(description string) string {
	if len(description) <= len(openapi3IdentifierPrefix) ||
		!strings.EqualFold(description[:len(openapi3IdentifierPrefix)], openapi3IdentifierPrefix) {
		return ""
	}
	rest := description[len(openapi3IdentifierPrefix):]
	if end := strings.IndexFunc(rest, func(r rune) bool { return !unicode.IsLetter(r) && r != ' ' }); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// openapi3ParameterInSuffix is the name suffix of a parameter location: Path, Query or Header.
func openapi3ParameterInSuffix(in string) string {
	if in == "" {
		return ""
	}
	return strings.ToUpper(in[:1]) + in[1:]
}

func (s *Server) openapi3MaybeAdd429(
	reg *openapi3SchemaRegistry,
	op *v3.Operation,
	loc i18n.Locale,
) {
	if op.Responses == nil {
		return
	}
	if op.Responses.Codes == nil {
		op.Responses.Codes = orderedmap.New[string, *v3.Response]()
	}
	if _, has := op.Responses.Codes.Get("429"); has {
		return
	}
	resp, err := s.openapi3PathResponse(reg, route.ResponseDescriptor{
		Schema:      &resterrors.Error{},
		Description: loc.GetD(route.SPECS_DOC_DOMAIN, "Too many requests"),
	}, loc)
	if err != nil {
		s.logger.Warn("failed to generate 429 response for specs", zap.Error(err))
		return
	}
	op.Responses.Codes.Set("429", resp)
}

func (s *Server) openapi3MaybeAdd408(
	reg *openapi3SchemaRegistry,
	op *v3.Operation,
	loc i18n.Locale,
) {
	if op.Responses == nil {
		return
	}
	if op.Responses.Codes == nil {
		op.Responses.Codes = orderedmap.New[string, *v3.Response]()
	}
	if _, has := op.Responses.Codes.Get("408"); has {
		return
	}
	resp, err := s.openapi3PathResponse(reg, route.ResponseDescriptor{
		Schema:      &resterrors.Error{},
		Description: loc.GetC(resterrors.REST_ERRORS_CONTEXT, "Request timed out while reading"),
	}, loc)
	if err != nil {
		s.logger.Warn("failed to generate 408 response for specs", zap.Error(err))
		return
	}
	op.Responses.Codes.Set("408", resp)
}

func (s *Server) openapi3MaybeAdd503(
	reg *openapi3SchemaRegistry,
	op *v3.Operation,
	loc i18n.Locale,
) {
	if op.Responses == nil {
		return
	}
	if op.Responses.Codes == nil {
		op.Responses.Codes = orderedmap.New[string, *v3.Response]()
	}
	if _, has := op.Responses.Codes.Get("503"); has {
		return
	}
	resp, err := s.openapi3PathResponse(reg, route.ResponseDescriptor{
		Schema:      &resterrors.Error{},
		Description: loc.GetC(resterrors.REST_ERRORS_CONTEXT, "Server timed out while generating the response"),
	}, loc)
	if err != nil {
		s.logger.Warn("failed to generate 503 response for specs", zap.Error(err))
		return
	}
	op.Responses.Codes.Set("503", resp)
}

func (s *Server) openapi3PathOperationParameters(specs route.Options) ([]*v3.Parameter, error) {
	v := reflect.ValueOf(specs.Input)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil, nil
	}

	v = v.Elem()
	fields := Openapi3FlatFields(v)
	res := make([]*v3.Parameter, 0, len(fields))
	patterns := Openapi3PathParamPatterns(specs.Path)

	for _, f := range fields {
		param, err := s.openapi3PathOperationParameter(f.Value, f.StructField.Tag, patterns)
		if err != nil {
			return nil, fmt.Errorf("failed to generate parameters for [%s]: %w", f.StructField.Name, err)
		}
		if param != nil {
			res = append(res, param)
		}
	}
	return res, nil
}

func (s *Server) openapi3PathOperationBody(
	reg *openapi3SchemaRegistry,
	specs route.Options,
	loc i18n.Locale,
) (*v3.RequestBody, error) {
	if !specs.DecodeBody {
		return nil, nil
	}

	v := reflect.ValueOf(specs.Input)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil, nil
	}

	v = v.Elem()
	t := v.Type()
	properties := orderedmap.New[string, *base.SchemaProxy]()
	var requireds []string

	for _, f := range Openapi3FlatFields(v) {
		tags := f.StructField.Tag
		if tags.Get("path") != "" || tags.Get("query") != "" || tags.Get("header") != "" || tags.Get("json") == "" {
			continue
		}
		schema, required, description, err := s.openapi3SchemaIn(openapi3SchemaScope{reg, loc}, f.Value, tags)
		if err != nil {
			return nil, fmt.Errorf("failed to generate schema for body property [%s]: %w", f.StructField.Name, err)
		}
		name, required2 := openapi3JSONPropertyInTag(tags)
		schema.Description = loc.GetD(route.SPECS_DOC_DOMAIN, description)
		properties.Set(name, base.CreateSchemaProxy(schema))
		if required || required2 {
			requireds = append(requireds, name)
		}
	}

	bodyType := openapi3BodyType(t)
	schemaRef := reg.openapi3RegisterSchema(path.Base(bodyType.PkgPath()), bodyType.Name(), &base.Schema{
		Type:       []string{oapi3ObjectType},
		Properties: properties,
		Required:   requireds,
	})

	content := orderedmap.New[string, *v3.MediaType]()
	content.Set("application/json", &v3.MediaType{
		Schema: schemaRef,
	})

	reqd := true
	return &v3.RequestBody{
		Required: &reqd,
		Content:  content,
	}, nil
}

func (s *Server) openapi3PathResponses(
	reg *openapi3SchemaRegistry,
	specs route.Options,
	loc i18n.Locale,
) (*v3.Responses, error) {
	if specs.Responses == nil {
		return nil, nil
	}
	codes := orderedmap.New[string, *v3.Response]()
	for code, resp := range specs.Responses {
		v, err := s.openapi3PathResponse(reg, resp, loc)
		if err != nil {
			return nil, fmt.Errorf("failed to generate response for [%d]: %w", code, err)
		}
		if specs.PaginationOutput {
			reg.paginated = true
			openapi3AddPaginationHeaders(v)
		}
		codes.Set(strconv.Itoa(code), v)
	}
	return &v3.Responses{Codes: codes}, nil
}

func (s *Server) openapi3PathResponse(
	reg *openapi3SchemaRegistry,
	resp route.ResponseDescriptor,
	loc i18n.Locale,
) (*v3.Response, error) {
	out, err := s.openapi3BuildPathResponse(reg, resp, loc)
	if err != nil {
		return nil, err
	}
	reg.messages[out] = resp.Description
	return out, nil
}

func (s *Server) openapi3BuildPathResponse(
	reg *openapi3SchemaRegistry,
	resp route.ResponseDescriptor,
	loc i18n.Locale,
) (*v3.Response, error) {
	v := reflect.ValueOf(resp.Schema)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return &v3.Response{
			Description: loc.GetD(route.SPECS_DOC_DOMAIN, resp.Description),
		}, nil
	}

	hdrs, err := s.openapi3PathResponseHeaders(v.Elem(), loc)
	if err != nil {
		return nil, fmt.Errorf("failed to generate headers: %w", err)
	}

	// Streaming routes advertise raw bytes rather than a JSON object.
	// route.BinaryResponse carries no fields, so the regular property
	// walk would emit an empty object schema and mislead every client
	// generator into parsing the download as JSON.
	if _, ok := resp.Schema.(*route.BinaryResponse); ok {
		return &v3.Response{
			Content:     openapi3BinaryContent(),
			Description: loc.GetD(route.SPECS_DOC_DOMAIN, resp.Description),
			Headers:     hdrs,
		}, nil
	}

	content, err := s.openapi3PathResponseContent(reg, v.Elem(), v.Elem().Type(), loc)
	if err != nil {
		return nil, fmt.Errorf("failed to generate content: %w", err)
	}
	return &v3.Response{
		Content:     content,
		Description: loc.GetD(route.SPECS_DOC_DOMAIN, resp.Description),
		Headers:     hdrs,
	}, nil
}

func (s *Server) openapi3PathResponseHeaders(
	v reflect.Value,
	loc i18n.Locale,
) (*orderedmap.Map[string, *v3.Header], error) {
	hdrs := orderedmap.New[string, *v3.Header]()
	for _, f := range Openapi3FlatFields(v) {
		tags := f.StructField.Tag
		header := http.CanonicalHeaderKey(tags.Get("header"))
		if header == "" {
			continue
		}
		schema, required, description, err := s.Openapi3Schema(f.Value, tags)
		if err != nil {
			return nil, fmt.Errorf("failed to generate schema for header [%s]: %w", f.StructField.Name, err)
		}
		hdrs.Set(header, &v3.Header{
			Description: loc.GetD(route.SPECS_DOC_DOMAIN, description),
			Schema:      base.CreateSchemaProxy(schema),
			Required:    required,
		})
	}
	return hdrs, nil
}

// openapi3PaginationHeaders defines the headers of a paginated response, for components/headers.
func openapi3PaginationHeaders() *orderedmap.Map[string, *v3.Header] {
	hdrs := orderedmap.New[string, *v3.Header]()
	hdrs.Set("Content-Range", &v3.Header{
		Description: "Pagination range and total count (e.g. items=0-9/25)",
		Schema: base.CreateSchemaProxy(&base.Schema{
			Type:    []string{oapi3StringType},
			Pattern: `^items=\d+-\d+/\d+$`,
			Example: openapi3YAMLScalarNode("items=0-9/25"),
		}),
	})
	hdrs.Set("Link", &v3.Header{
		Description: "Pagination links with rel=first, rel=prev, rel=next, rel=last",
		Schema: base.CreateSchemaProxy(&base.Schema{
			Type: []string{oapi3StringType},
		}),
	})
	return hdrs
}

// openapi3AddPaginationHeaders references the pagination headers from a response.
func openapi3AddPaginationHeaders(resp *v3.Response) {
	if resp.Headers == nil {
		resp.Headers = orderedmap.New[string, *v3.Header]()
	}
	for name := range openapi3PaginationHeaders().KeysFromOldest() {
		resp.Headers.Set(name, &v3.Header{Reference: "#/components/headers/" + name})
	}
}

// openapi3BinaryContent builds the media-type map for a response that
// streams raw bytes.
func openapi3BinaryContent() *orderedmap.Map[string, *v3.MediaType] {
	content := orderedmap.New[string, *v3.MediaType]()
	content.Set("application/octet-stream", &v3.MediaType{
		Schema: base.CreateSchemaProxy(&base.Schema{
			Type:   []string{oapi3StringType},
			Format: "binary",
		}),
	})
	return content
}

func (s *Server) openapi3PathResponseContent(
	reg *openapi3SchemaRegistry,
	v reflect.Value,
	t reflect.Type,
	loc i18n.Locale,
) (*orderedmap.Map[string, *v3.MediaType], error) {
	properties := orderedmap.New[string, *base.SchemaProxy]()
	var requireds []string

	for _, f := range Openapi3FlatFields(v) {
		tags := f.StructField.Tag
		name, required := openapi3JSONPropertyInTag(tags)
		if name == "" {
			continue
		}
		schema, required2, description, err := s.openapi3SchemaIn(openapi3SchemaScope{reg, loc}, f.Value, tags)
		if err != nil {
			return nil, fmt.Errorf("failed to generate schema for body property [%s]: %w", f.StructField.Name, err)
		}
		schema.Description = loc.GetD(route.SPECS_DOC_DOMAIN, description)
		if required || required2 {
			requireds = append(requireds, name)
		}
		properties.Set(name, base.CreateSchemaProxy(schema))
	}

	schemaRef := reg.openapi3RegisterSchema(path.Base(t.PkgPath()), t.Name(), &base.Schema{
		Type:       []string{oapi3ObjectType},
		Required:   requireds,
		Properties: properties,
	})

	content := orderedmap.New[string, *v3.MediaType]()
	content.Set("application/json", &v3.MediaType{
		Schema: schemaRef,
	})
	return content, nil
}

func (s *Server) openapi3PathOperationParameter(
	field reflect.Value,
	tags reflect.StructTag,
	pathPatterns map[string]string,
) (*v3.Parameter, error) {
	if tags.Get("path") == "" && tags.Get("query") == "" && tags.Get("header") == "" {
		return nil, nil
	}
	schema, required, description, err := s.Openapi3Schema(field, tags)
	if err != nil {
		return nil, fmt.Errorf("failed to generate schema: %w", err)
	}

	var param *v3.Parameter
	if tags.Get("path") != "" {
		name := tags.Get("path")
		if pattern, ok := pathPatterns[name]; ok {
			schema.Pattern = pattern
		}
		reqd := true
		param = &v3.Parameter{
			Description: description,
			In:          "path",
			Name:        name,
			Required:    &reqd,
			Schema:      base.CreateSchemaProxy(schema),
		}
	}
	if tags.Get("query") != "" {
		param = &v3.Parameter{
			Description: description,
			In:          "query",
			Name:        tags.Get("query"),
			Required:    &required,
			Schema:      base.CreateSchemaProxy(schema),
		}
	}
	if tags.Get("header") != "" {
		param = &v3.Parameter{
			Description: description,
			In:          "header",
			Name:        tags.Get("header"),
			Required:    &required,
			Schema:      base.CreateSchemaProxy(schema),
		}
	}
	return param, nil
}

// Openapi3Schema derives an OpenAPI v3 schema, required flag, and description
// from a reflected field value and its struct tags. Nested structs are inlined.
func (s *Server) Openapi3Schema(
	field reflect.Value,
	tags reflect.StructTag,
) (*base.Schema, bool, string, error) {
	return s.openapi3SchemaIn(openapi3SchemaScope{}, field, tags)
}

func openapi3SchemaString(schema *base.Schema, field reflect.Value) {
	schema.Type = []string{oapi3StringType}
	switch field.Type() {
	case reflect.TypeFor[resterrors.ErrorType]():
		for _, v := range resterrors.ErrorTypeValues() {
			schema.Enum = append(schema.Enum, openapi3YAMLScalarNode(string(v)))
		}
	case reflect.TypeFor[repository.Locale]():
		for _, v := range repository.AllLocaleValues() {
			schema.Enum = append(schema.Enum, openapi3YAMLScalarNode(string(v)))
		}
	}
}

func openapi3SchemaInt(schema *base.Schema, field reflect.Value) {
	schema.Type = []string{oapi3IntegerType}
	schema.Format = oapi3Int32Type
	if field.Type().Bits() > 32 {
		schema.Format = "int64"
	}
	minVal := float64(int(-1) << (field.Type().Bits() - 1))
	maxVal := float64(int(1)<<(field.Type().Bits()-1) - 1)
	schema.Minimum = &minVal
	schema.Maximum = &maxVal
}

func openapi3SchemaUint(schema *base.Schema, field reflect.Value) {
	schema.Type = []string{oapi3IntegerType}
	schema.Format = oapi3Int32Type
	if field.Type().Bits() > 16 {
		schema.Format = "int64"
	}
	minVal := float64(0)
	schema.Minimum = &minVal
	// The maximum of a 64-bit unsigned integer is not exact as a float64: it is left out.
	if bits := field.Type().Bits(); bits < 64 {
		maxVal := float64(uint64(1)<<bits - 1)
		schema.Maximum = &maxVal
	}
}

func openapi3SchemaFloat(schema *base.Schema, field reflect.Value) {
	schema.Type = []string{oapi3NumberType}
	schema.Format = oapi3FloatType
	if field.Type().Bits() > 32 {
		schema.Format = oapi3DoubleType
	}
}

func (s *Server) openapi3SchemaPointer(
	sc openapi3SchemaScope,
	field reflect.Value,
	tags reflect.StructTag,
) (*base.Schema, error) {
	elem := field
	if field.IsNil() {
		elem = reflect.New(field.Type().Elem())
	}
	schema, _, _, err := s.openapi3SchemaIn(sc, elem.Elem(), tags)
	if err != nil {
		return nil, err
	}
	schema.Nullable = new(true)
	return schema, nil
}

// openapi3PatchElem reports whether `t` is a [types.Patch] instance and
// returns its element type T (the pointee of its `Value` field).
func openapi3PatchElem(t reflect.Type) (reflect.Type, bool) {
	if t.PkgPath() != reflect.TypeFor[types.IDV7]().PkgPath() || !strings.HasPrefix(t.Name(), "Patch[") {
		return nil, false
	}
	value, ok := t.FieldByName("Value")
	if !ok || value.Type.Kind() != reflect.Pointer {
		return nil, false
	}
	return value.Type.Elem(), true
}

// openapi3SchemaPatch describes a [types.Patch] field as its element
// schema made nullable: `null` clears the field, omitting it leaves the
// field unchanged.
func (s *Server) openapi3SchemaPatch(
	sc openapi3SchemaScope,
	elem reflect.Type,
	tags reflect.StructTag,
) (*base.Schema, error) {
	schema, _, _, err := s.openapi3SchemaIn(sc, reflect.New(elem).Elem(), tags)
	if err != nil {
		return nil, err
	}
	schema.Nullable = new(true)
	return schema, nil
}

func (s *Server) openapi3SchemaStruct(sc openapi3SchemaScope, schema *base.Schema, field reflect.Value) error {
	switch field.Type() {
	case reflect.TypeFor[time.Time]():
		schema.Type = []string{oapi3StringType}
		schema.Format = "date-time"
	case reflect.TypeFor[types.NullIDV7]():
		schema.Nullable = new(true)
		fallthrough
	case reflect.TypeFor[types.IDV7]():
		schema.Type = []string{oapi3StringType}
		schema.Format = oapi3UuidType
	default:
		schema.Type = []string{oapi3ObjectType}
		properties := orderedmap.New[string, *base.SchemaProxy]()
		var requireds []string
		for _, f := range Openapi3FlatFields(field) {
			name, req := openapi3JSONPropertyInTag(f.StructField.Tag)
			if name == "" {
				continue
			}
			propSchema, req2, desc, err := s.openapi3SchemaIn(sc, f.Value, f.StructField.Tag)
			if err != nil {
				return fmt.Errorf(
					"failed to generate schema for field [%s]: %w", f.StructField.Name, err,
				)
			}
			propSchema.Description = sc.describe(desc)
			if req || req2 {
				requireds = append(requireds, name)
			}
			properties.Set(name, base.CreateSchemaProxy(propSchema))
		}
		schema.Required = requireds
		schema.Properties = properties
	}
	return nil
}

func (s *Server) openapi3SchemaSlice(sc openapi3SchemaScope, schema *base.Schema, field reflect.Value) error {
	switch {
	case field.Type() == reflect.TypeFor[json.RawMessage]():
		// Raw JSON is an object at runtime (event data, message payloads).
		schema.Type = []string{oapi3ObjectType}
		schema.AdditionalProperties = &base.DynamicValue[*base.SchemaProxy, bool]{N: 1, B: true}
		return nil
	case field.Type().Elem().Kind() == reflect.Uint8:
		// encoding/json writes byte slices as base64 strings.
		schema.Type = []string{oapi3StringType}
		schema.Format = oapi3ByteType
		return nil
	}
	schema.Type = []string{oapi3ArrayType}
	item, err := s.openapi3SchemaElem(sc, field.Type().Elem())
	if err != nil {
		return err
	}
	schema.Items = &base.DynamicValue[*base.SchemaProxy, bool]{N: 0, A: item}
	return nil
}

func (s *Server) openapi3SchemaMap(sc openapi3SchemaScope, schema *base.Schema, field reflect.Value) error {
	if field.Type().Key().Kind() != reflect.String {
		return fmt.Errorf("unsupported map key type %s", field.Type().Key())
	}
	schema.Type = []string{oapi3ObjectType}
	value, err := s.openapi3SchemaElem(sc, field.Type().Elem())
	if err != nil {
		return err
	}
	schema.AdditionalProperties = &base.DynamicValue[*base.SchemaProxy, bool]{N: 0, A: value}
	return nil
}

// openapi3SchemaValidations applies a `validate` tag to a schema. The
// validators after a `dive` apply to the items of an array, or the values
// of a map, and may dive again.
func (s *Server) openapi3SchemaValidations(
	schema *base.Schema,
	typ reflect.Type,
	specs string,
) (bool, error) {
	required := false
	if specs == "" {
		return required, nil
	}
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if elem, ok := openapi3PatchElem(typ); ok {
		// A patch is described as its element: its bounds are the
		// element's (a string's length, not a struct's).
		typ = elem
	}
	kind := typ.Kind()
	own := strings.Split(specs, ",")
	if at := slices.IndexFunc(own, func(v string) bool { return strings.TrimSpace(v) == "dive" }); at >= 0 {
		if err := s.openapi3SchemaDive(schema, typ, strings.Join(own[at+1:], ",")); err != nil {
			return false, err
		}
		own = own[:at]
	}
	var excluded []*yaml.Node
	for _, validation := range own {
		validation = strings.TrimSpace(validation)
		if validation == "" {
			continue
		}
		parts := strings.SplitN(validation, "=", 2)
		validator := strings.ToLower(strings.TrimSpace(parts[0]))
		args := ""
		if len(parts) > 1 {
			args = strings.TrimSpace(parts[1])
		}
		var forRequired bool
		var err error
		switch validator {
		case "len":
			err = s.openapi3SchemaValidationLen(schema, kind, args)
		case "datetime":
			openapi3SchemaValidationDatetime(schema, args)
		case "ne":
			excluded = append(excluded, openapi3YAMLValueNode(kind, args))
		case "eq":
			err = s.openapi3SchemaValidationEq(schema, kind, args)
		default:
			forRequired, err = s.openapi3SchemaValidation(schema, kind, validator, args)
		}
		if err != nil {
			return false, fmt.Errorf("failed to generate validation for validator [%s]: %w", validator, err)
		}
		if forRequired {
			required = true
		}
	}
	if len(excluded) > 0 {
		// Every `ne` of a field: none of these values.
		schema.Not = base.CreateSchemaProxy(&base.Schema{Enum: excluded})
	}
	return required, nil
}

func (s *Server) openapi3SchemaValidation(
	schema *base.Schema,
	kind reflect.Kind,
	validator, args string,
) (bool, error) {
	switch validator {
	case "max":
		if err := s.openapi3SchemaValidationMinMax(false, schema, kind, args); err != nil {
			return false, err
		}
	case "min":
		if err := s.openapi3SchemaValidationMinMax(true, schema, kind, args); err != nil {
			return false, err
		}
	case "email":
		if err := s.openapi3SchemaValidationEmail(schema, kind); err != nil {
			return false, err
		}
	case "number":
		// Digits only, for a string; a number has nothing more to say.
		if kind == reflect.String {
			schema.Pattern = "^[0-9]+$"
		}
	case "oneof":
		nodes := make([]*yaml.Node, 0)
		for val := range strings.SplitSeq(args, " ") {
			nodes = append(nodes, openapi3YAMLScalarNode(strings.TrimSpace(val)))
		}
		schema.Enum = nodes
	case "required":
		return true, nil
	case "omitempty", "omitnil", "omitzero":
		return false, nil
	case "required_with", "required_with_all", "required_without", "required_without_all", "required_if",
		"required_unless", "excluded_with", "excluded_with_all", "excluded_without", "excluded_without_all",
		"excluded_if", "excluded_unless":
		// Required or refused depending on other fields: optional in the
		// schema, its description tells when it is needed or refused.
		return false, nil
	default:
		s.logger.Info("validator is not handled for specifications generation", zap.String("validator", validator))
	}
	return false, nil
}

// openapi3SchemaDive applies the validators after a `dive` to the item
// schema of an array, or the value schema of a map. Their `required` does
// not make the field required.
func (s *Server) openapi3SchemaDive(schema *base.Schema, typ reflect.Type, specs string) error {
	var inner *base.SchemaProxy
	switch {
	case typ.Kind() == reflect.Slice && schema.Items != nil:
		inner = schema.Items.A
	case typ.Kind() == reflect.Map && schema.AdditionalProperties != nil:
		inner = schema.AdditionalProperties.A
	}
	if inner == nil || inner.Schema() == nil {
		return nil
	}
	_, err := s.openapi3SchemaValidations(inner.Schema(), typ.Elem(), specs)
	return err
}

// openapi3SchemaValidationEq sets the only value allowed, as an enum of
// one; for arrays, maps and bytes, the validator compares their length.
func (s *Server) openapi3SchemaValidationEq(schema *base.Schema, kind reflect.Kind, value string) error {
	if kind == reflect.Slice || kind == reflect.Map {
		return s.openapi3SchemaValidationLen(schema, kind, value)
	}
	schema.Enum = []*yaml.Node{openapi3YAMLValueNode(kind, value)}
	return nil
}

// openapi3SchemaValidationLen sets an exact length: characters, items,
// properties, or base64 characters for bytes.
func (s *Server) openapi3SchemaValidationLen(schema *base.Schema, kind reflect.Kind, value string) error {
	if err := s.openapi3SchemaValidationMinMax(true, schema, kind, value); err != nil {
		return err
	}
	return s.openapi3SchemaValidationMinMax(false, schema, kind, value)
}

// openapi3SchemaValidationDatetime describes a `datetime=<Go layout>`
// string with the matching OpenAPI format, or its layout as an example.
func openapi3SchemaValidationDatetime(schema *base.Schema, layout string) {
	switch layout {
	case time.DateOnly:
		schema.Format = "date"
		schema.Example = openapi3YAMLScalarNode("2026-02-22")
	case time.RFC3339, time.RFC3339Nano:
		schema.Format = "date-time"
	case time.TimeOnly, "15:04":
		schema.Format = "time"
	default:
		schema.Example = openapi3YAMLScalarNode(layout)
	}
}

func (s *Server) openapi3SchemaValidationMinMax(
	minMode bool,
	schema *base.Schema,
	kind reflect.Kind,
	value string,
) error {
	what := "maximum"
	if minMode {
		what = "minimum"
	}
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return openapi3SetMinMaxFloat(minMode, schema, what, value)
	case reflect.Slice:
		if schema.Format == oapi3ByteType {
			// The bound counts bytes; the schema describes their base64 text.
			return openapi3SetMinMaxInt(
				minMode,
				what,
				openapi3Base64Length(value),
				&schema.MinLength,
				&schema.MaxLength,
			)
		}
		return openapi3SetMinMaxInt(minMode, what, value, &schema.MinItems, &schema.MaxItems)
	case reflect.String:
		return openapi3SetMinMaxInt(minMode, what, value, &schema.MinLength, &schema.MaxLength)
	case reflect.Map:
		return openapi3SetMinMaxInt(minMode, what, value, &schema.MinProperties, &schema.MaxProperties)
	case reflect.Invalid,
		reflect.Bool,
		reflect.Uintptr,
		reflect.Complex64,
		reflect.Complex128,
		reflect.Array,
		reflect.Chan,
		reflect.Func,
		reflect.Interface,
		reflect.Struct,
		reflect.Pointer,
		reflect.UnsafePointer:
		s.logger.Info("cannot handle kind for min/max", zap.String("kind", kind.String()))
	}
	return nil
}

func openapi3SetMinMaxFloat(minMode bool, schema *base.Schema, what, value string) error {
	v, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return fmt.Errorf("%s is not a valid %s value", what, value)
	}
	if minMode {
		schema.Minimum = &v
	} else {
		schema.Maximum = &v
	}
	return nil
}

func openapi3SetMinMaxInt(minMode bool, what, value string, minDst, maxDst **int64) error {
	v, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fmt.Errorf("%s is not a valid %s value", what, value)
	}
	if minMode {
		*minDst = &v
	} else {
		*maxDst = &v
	}
	return nil
}

func (s *Server) openapi3SchemaValidationEmail(schema *base.Schema, kind reflect.Kind) error {
	if kind != reflect.String {
		return fmt.Errorf("email cannot be used on type %s", kind.String())
	}
	schema.Example = openapi3YAMLScalarNode("john@doe.com")
	schema.Format = "email"
	return nil
}

// openapi3YAMLValueNode is a value of a field of `kind`: a number for
// numeric fields, a string otherwise.
func openapi3YAMLValueNode(kind reflect.Kind, val string) *yaml.Node {
	switch {
	case kind >= reflect.Int && kind <= reflect.Uint64:
		return &yaml.Node{Kind: yaml.ScalarNode, Value: val, Tag: "!!int"}
	case kind == reflect.Float32 || kind == reflect.Float64:
		return &yaml.Node{Kind: yaml.ScalarNode, Value: val, Tag: "!!float"}
	}
	return openapi3YAMLScalarNode(val)
}

func openapi3YAMLScalarNode(val string) *yaml.Node {
	node := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: val,
		Tag:   "!!str",
	}
	if openapi3YAML11Ambiguous(val) {
		node.Style = yaml.DoubleQuotedStyle
	}
	return node
}

// openapi3YAML11Ambiguous tells a string that YAML 1.1 parsers read as a
// boolean or null when unquoted (`off`, `yes`, `~`...): the encoder follows
// YAML 1.2 and leaves it plain, so client generators would turn an `off`
// enum value into `false`.
func openapi3YAML11Ambiguous(val string) bool {
	switch val {
	case "y", "Y", "yes", "Yes", "YES", "n", "N", "no", "No", "NO",
		"true", "True", "TRUE", "false", "False", "FALSE",
		"on", "On", "ON", "off", "Off", "OFF",
		"~", "null", "Null", "NULL", "":
		return true
	}
	return false
}

func openapi3JSONPropertyInTag(tags reflect.StructTag) (string, bool) {
	v := tags.Get("json")
	if v == "" {
		return "", false
	}
	required := true
	parts := strings.Split(v, ",")
	name := strings.TrimSpace(parts[0])
	if len(parts) > 1 {
		for _, modifier := range parts[1:] {
			modifier = strings.TrimSpace(modifier)
			if modifier == "omitempty" || modifier == "omitzero" {
				required = false
				break
			}
		}
	}
	return name, required
}

// openapi3Base64Length turns a bound in bytes into the length of their
// padded base64 text; a value that is not a number is returned as is, for
// the caller to report.
func openapi3Base64Length(value string) string {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return value
	}
	return strconv.FormatInt((n+2)/3*4, 10)
}

// openapi3SortResponses orders an operation's responses by status code,
// ascending; other keys (default, 2XX ranges) come last, in their order.
func openapi3SortResponses(op *v3.Operation) {
	if op.Responses == nil || op.Responses.Codes == nil {
		return
	}
	type entry struct {
		code string
		resp *v3.Response
	}
	var entries []entry
	for pair := op.Responses.Codes.Oldest(); pair != nil; pair = pair.Next() {
		entries = append(entries, entry{code: pair.Key, resp: pair.Value})
	}
	rank := func(code string) int {
		if n, err := strconv.Atoi(code); err == nil {
			return n
		}
		return math.MaxInt
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(rank(a.code), rank(b.code)) })
	sorted := orderedmap.New[string, *v3.Response]()
	for _, e := range entries {
		sorted.Set(e.code, e.resp)
	}
	op.Responses.Codes = sorted
}

// openapi3SchemaScope is what nested schemas are built with: the registry their named object
// types become components of, and the locale of their descriptions. The zero scope inlines
// them, untranslated.
type openapi3SchemaScope struct {
	reg *openapi3SchemaRegistry
	loc i18n.Locale
}

// openapi3SchemaIn is [Server.Openapi3Schema] within a scope.
func (s *Server) openapi3SchemaIn(
	sc openapi3SchemaScope,
	field reflect.Value,
	tags reflect.StructTag,
) (*base.Schema, bool, string, error) {
	schema := &base.Schema{}
	if v := tags.Get("default"); v != "" {
		schema.Default = openapi3YAMLScalarNode(v)
	}
	if v := tags.Get("example"); v != "" {
		schema.Example = openapi3YAMLScalarNode(v)
	}

	var err error
	switch field.Kind() {
	case reflect.String:
		openapi3SchemaString(schema, field)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		openapi3SchemaInt(schema, field)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		openapi3SchemaUint(schema, field)
	case reflect.Float32, reflect.Float64:
		openapi3SchemaFloat(schema, field)
	case reflect.Bool:
		schema.Type = []string{oapi3BooleanType}
	case reflect.Pointer:
		schema, err = s.openapi3SchemaPointer(sc, field, tags)
		if err != nil {
			return nil, false, "", err
		}
	case reflect.Struct:
		if elem, ok := openapi3PatchElem(field.Type()); ok {
			schema, err = s.openapi3SchemaPatch(sc, elem, tags)
		} else {
			err = s.openapi3SchemaStruct(sc, schema, field)
		}
		if err != nil {
			return nil, false, "", err
		}
	case reflect.Slice:
		if err = s.openapi3SchemaSlice(sc, schema, field); err != nil {
			return nil, false, "", err
		}
	case reflect.Map:
		if err = s.openapi3SchemaMap(sc, schema, field); err != nil {
			return nil, false, "", err
		}
	case reflect.Invalid,
		reflect.Uintptr,
		reflect.Complex64,
		reflect.Complex128,
		reflect.Array,
		reflect.Chan,
		reflect.Func,
		reflect.Interface,
		reflect.UnsafePointer:
		return nil, false, "", fmt.Errorf("unsupported type %s", field.Type())
	}

	if _, deprecated := tags.Lookup("deprecated"); deprecated {
		schema.Deprecated = new(true)
	}

	required, err := s.openapi3SchemaValidations(schema, field.Type(), tags.Get("validate"))
	if err != nil {
		return nil, false, "", fmt.Errorf("failed to generate validation schema: %w", err)
	}

	return schema, required, tags.Get("description"), nil
}

// describe translates a nested field's description when the scope has a locale.
func (sc openapi3SchemaScope) describe(description string) string {
	if sc.loc == nil || description == "" {
		return description
	}
	return sc.loc.GetD(route.SPECS_DOC_DOMAIN, description)
}

// openapi3SchemaElem is the schema of a slice item or map value: a reference to a component for a
// named object type when the scope has a registry, so the same type has one schema wherever it is
// used; inline otherwise.
func (s *Server) openapi3SchemaElem(sc openapi3SchemaScope, t reflect.Type) (*base.SchemaProxy, error) {
	schema, _, _, err := s.openapi3SchemaIn(sc, reflect.New(t).Elem(), "")
	if err != nil {
		return nil, err
	}
	named := t.Kind() == reflect.Struct && t.Name() != "" && t.PkgPath() != ""
	if sc.reg == nil || !named || !slices.Equal(schema.Type, []string{oapi3ObjectType}) {
		return base.CreateSchemaProxy(schema), nil
	}
	return sc.reg.openapi3RegisterSchema(path.Base(t.PkgPath()), t.Name(), schema), nil
}

// openapi3BodyType is the type a request body schema is named after: the input itself, or the one
// struct it embeds that holds all of its JSON fields, so inputs of several routes embedding the same
// body share its schema.
func openapi3BodyType(t reflect.Type) reflect.Type {
	var body reflect.Type
	for f := range t.Fields() {
		if !f.Anonymous {
			if name, _ := openapi3JSONPropertyInTag(f.Tag); name != "" {
				return t
			}
			continue
		}
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct || !openapi3HasJSONFields(ft) {
			continue
		}
		if body != nil {
			return t
		}
		body = ft
	}
	if body == nil || body.Name() == "" {
		return t
	}
	return body
}

// openapi3HasJSONFields tells whether a struct, or one it embeds, has a JSON body field.
func openapi3HasJSONFields(t reflect.Type) bool {
	for f := range t.Fields() {
		if name, _ := openapi3JSONPropertyInTag(f.Tag); name != "" && !f.Anonymous {
			return true
		}
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if f.Anonymous && ft.Kind() == reflect.Struct && openapi3HasJSONFields(ft) {
			return true
		}
	}
	return false
}
