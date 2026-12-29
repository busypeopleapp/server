// Package main holds the route inputs code generator.
package main

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/dave/jennifer/jen"
)

func main() {
	inFile := flag.String("in", "", "Go source file to parse")
	flag.Parse()

	if *inFile == "" {
		fmt.Fprintln(os.Stderr, "Usage: go tool inputs -in <file.go>")
		os.Exit(1)
	}

	if err := Run(*inFile); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Run generates the input parser file for the given Go source file.
//
//nolint:gocognit // Yes a generator can be complex.
func Run(inFile string) error {
	dir := filepath.Dir(inFile)
	fset := token.NewFileSet()

	// Parse all .go files in the package directory to resolve constants and struct definitions.
	pkgFiles, err := parseDir(fset, dir)
	if err != nil {
		return fmt.Errorf("failed to parse package in %s: %w", dir, err)
	}

	consts := collectConsts(pkgFiles)
	structs := collectStructs(pkgFiles)
	funcs := collectFuncInputTypes(pkgFiles)
	imports := collectImports(pkgFiles)

	modulePath, moduleRoot, err := findModuleInfo(dir)
	if err != nil {
		return fmt.Errorf("failed to find module info: %w", err)
	}
	unmarshalTypes := resolveExternalPackages(fset, structs, imports, modulePath, moduleRoot)

	// Parse the target file.
	file, err := parser.ParseFile(fset, inFile, nil, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("failed to parse %s: %w", inFile, err)
	}

	var routes []routeInfo
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fnName := routeFuncName(call)
		if fnName == "" {
			return true
		}
		info := extractCallInfo(call, consts, funcs)
		info.hasInput = inputRouteFuncs[fnName]
		if info.hasInput {
			info.fields, info.embeds = lookupStructInfo(info.inputType, structs)
			for _, e := range info.embeds {
				if unmarshalTypes[strings.TrimPrefix(e, "*")] {
					info.unmarshalEmbeds = append(info.unmarshalEmbeds, e)
				}
			}
			info.checkerEmbeds = findEmbedsByMap(info.embeds, imports, checkerEmbeds)
			info.authEmbeds = findAuthEmbeds(info.inputType, structs, imports)
		}
		info.inHeaders = extractHeaderNames(info.fields)
		info.outHeaders = extractResponseHeaders(call, structs)
		routes = append(routes, info)
		return true
	})

	if len(routes) == 0 {
		return nil
	}

	absInFile, _ := filepath.Abs(inFile)
	relFile, _ := filepath.Rel(moduleRoot, absInFile)
	for _, r := range routes {
		if !r.hasInput {
			continue
		}
		if len(r.authEmbeds) == 0 {
			return fmt.Errorf(
				"error in %s: route [%s %s] input struct %q does not embed an auth type.\n"+
					"Every route must embed exactly one of: auth.MaybeAuthenticatedUser, auth.AuthenticatedUser, "+
					"auth.AuthenticatedInstanceAdmin, workspace.AuthenticatedWorkspaceUser, "+
					"workspace.AuthenticatedWorkspaceAdmin, saas.AuthenticatedSaaS",
				relFile, r.method, r.path, r.inputType,
			)
		}
		if errShadow := checkFieldShadowing(r.inputType, structs); errShadow != nil {
			return fmt.Errorf("error in %s: route [%s %s] %w", relFile, r.method, r.path, errShadow)
		}
		if errUnsupported := checkUnsupportedFieldTypes(
			r.inputType,
			r.fields,
			relFile,
			r.method,
			r.path,
		); errUnsupported != nil {
			return errUnsupported
		}
		if len(r.authEmbeds) > 1 {
			return fmt.Errorf(
				"error in %s: route [%s %s] input struct %q embeds multiple auth types: %s.\n"+
					"Every route must embed exactly one auth type",
				relFile, r.method, r.path, r.inputType, strings.Join(r.authEmbeds, ", "),
			)
		}
	}

	baseName := strings.TrimSuffix(filepath.Base(inFile), ".go")
	outFile := strings.TrimSuffix(inFile, ".go") + ".gen.go"
	if errGenerate := generateFile(outFile, file.Name.Name, baseName, routes); errGenerate != nil {
		return fmt.Errorf("failed to generate %s: %w", outFile, errGenerate)
	}
	return nil
}

const (
	typeString   = "string"
	typeFloat32  = "float32"
	typeTime     = "time.Time"
	typePtrTime  = "*time.Time"
	typeIDV7     = "types.IDV7"
	typeNullIDV7 = "types.NullIDV7"
)

type fieldInfo struct {
	name         string
	typeName     string   // e.g. "string", "types.IDV7", "bool", "int64"
	tag          string   // source: "query", "header", "path", or "" for json-only
	tagValue     string   // the tag value, e.g. "foo", "toto", "value"
	transforms   []string // e.g. ["lowercase", "trimSpaces"]
	defaultValue string   // default value when the field is empty/absent
}

type routeInfo struct {
	funcName        string
	hasInput        bool
	method          string
	path            string
	inputType       string
	fields          []fieldInfo
	embeds          []string // embedded type names, e.g. "route.PaginationInput"
	unmarshalEmbeds []string // subset of embeds that have an UnmarshalHeaders method
	checkerEmbeds   []string // all embeds with Check(r) for code generation
	authEmbeds      []string // auth-only embeds (used for exactly-one validation)
	inHeaders       []string // canonical header names from input struct
	outHeaders      []string // canonical header names from response structs
}

// parseDir parses all .go files in the given directory, skipping test files.
func parseDir(fset *token.FileSet, dir string) ([]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, errParse := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if errParse != nil {
			return nil, errParse
		}
		files = append(files, f)
	}
	return files, nil
}

// collectConsts walks all package-level const declarations and collects
// those initialized with a string literal: name -> unquoted value.
//
//nolint:gocognit // Reflection is complex and verbose.
func collectConsts(files []*ast.File) map[string]string {
	consts := make(map[string]string)
	for _, file := range files {
		for _, decl := range file.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if !ok || genDecl.Tok != token.CONST {
				continue
			}
			for _, spec := range genDecl.Specs {
				vs, okValue := spec.(*ast.ValueSpec)
				if !okValue || len(vs.Names) != 1 || len(vs.Values) != 1 {
					continue
				}
				lit, okLit := vs.Values[0].(*ast.BasicLit)
				if !okLit || lit.Kind != token.STRING {
					continue
				}
				v, err := strconv.Unquote(lit.Value)
				if err != nil {
					continue
				}
				consts[vs.Names[0].Name] = v
			}
		}
	}
	return consts
}

type structDef struct {
	fields []structField
}

type structField struct {
	name     string
	typeName string
	tag      string
}

// collectStructs walks all package-level type declarations and collects struct definitions.
//
//nolint:gocognit // Reflection is complex and verbose.
func collectStructs(files []*ast.File) map[string]structDef {
	structs := make(map[string]structDef)
	for _, file := range files {
		for _, decl := range file.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if !ok || genDecl.Tok != token.TYPE {
				continue
			}
			for _, spec := range genDecl.Specs {
				ts, okSpec := spec.(*ast.TypeSpec)
				if !okSpec {
					continue
				}
				st, okStruct := ts.Type.(*ast.StructType)
				if !okStruct {
					continue
				}
				var fields []structField
				for _, f := range st.Fields.List {
					tag := ""
					if f.Tag != nil {
						tag, _ = strconv.Unquote(f.Tag.Value)
					}
					typeName := exprToString(f.Type)
					if len(f.Names) == 0 {
						// Embedded field.
						fields = append(fields, structField{
							name:     "",
							typeName: typeName,
							tag:      tag,
						})
						continue
					}
					for _, name := range f.Names {
						fields = append(fields, structField{
							name:     name.Name,
							typeName: typeName,
							tag:      tag,
						})
					}
				}
				structs[ts.Name.Name] = structDef{fields: fields}
			}
		}
	}
	return structs
}

// checkFieldShadowing returns an error if any named field in the struct shadows
// a field from one of its embedded types.
func checkFieldShadowing(inputType string, structs map[string]structDef) error {
	sd, ok := structs[inputType]
	if !ok {
		return nil
	}

	embedFields := collectEmbedFieldNames(sd, structs)
	for _, f := range sd.fields {
		if f.name == "" {
			continue
		}
		if embed, okEmbed := embedFields[f.name]; okEmbed {
			return fmt.Errorf(
				"field %q in struct %q shadows field from embedded type %q",
				f.name, inputType, embed,
			)
		}
	}
	return nil
}

// collectEmbedFieldNames recursively collects all named fields from embedded
// structs and returns a map from field name to the embed type that owns it.
func collectEmbedFieldNames(sd structDef, structs map[string]structDef) map[string]string {
	names := make(map[string]string)
	for _, f := range sd.fields {
		if f.name != "" {
			continue
		}
		embedType := strings.TrimPrefix(f.typeName, "*")
		embedSD, ok := structs[embedType]
		if !ok {
			continue
		}
		for _, ef := range embedSD.fields {
			if ef.name != "" {
				names[ef.name] = embedType
			}
		}
		// Recurse into nested embeds.
		maps.Copy(names, collectEmbedFieldNames(embedSD, structs))
	}
	return names
}

func lookupStructInfo(inputType string, structs map[string]structDef) ([]fieldInfo, []string) {
	sd, ok := structs[inputType]
	if !ok {
		return nil, nil
	}

	var fields []fieldInfo
	var embeds []string
	for _, f := range sd.fields {
		if f.name == "" {
			embeds = append(embeds, f.typeName)
			localType := strings.TrimPrefix(f.typeName, "*")
			subFields, subEmbeds := lookupStructInfo(localType, structs)
			fields = append(fields, subFields...)
			embeds = append(embeds, subEmbeds...)
			continue
		}
		tags := reflect.StructTag(f.tag)

		fi := fieldInfo{
			name:     f.name,
			typeName: f.typeName,
		}
		if t := tags.Get("transform"); t != "" {
			fi.transforms = parseTransforms(t)
		}
		if d := tags.Get("default"); d != "" {
			fi.defaultValue = d
		}
		for _, source := range []string{"query", "header", "path"} {
			if v := tags.Get(source); v != "" {
				fi.tag = source
				fi.tagValue = v
				break
			}
		}
		if fi.tag != "" || len(fi.transforms) > 0 {
			fields = append(fields, fi)
		}
	}
	return fields, embeds
}

// parseTransforms splits a comma-separated transform tag into individual transform names.
func parseTransforms(tag string) []string {
	var transforms []string
	for t := range strings.SplitSeq(tag, ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			transforms = append(transforms, t)
		}
	}
	return transforms
}

// collectImports returns a map from local package alias to all import paths
// using that alias. Multiple packages can share the same alias (e.g. "auth"
// for both "internal/pkg/auth" and "internal/pkg/rest/middlewares/auth").
func collectImports(files []*ast.File) map[string][]string {
	imports := make(map[string][]string)
	for _, file := range files {
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			var alias string
			if imp.Name != nil {
				alias = imp.Name.Name
			} else {
				parts := strings.Split(path, "/")
				alias = parts[len(parts)-1]
			}
			if alias == "." || alias == "_" {
				continue
			}
			if !slices.Contains(imports[alias], path) {
				imports[alias] = append(imports[alias], path)
			}
		}
	}
	return imports
}

// findModuleInfo walks up from dir to find go.mod and returns the module path and root directory.
func findModuleInfo(dir string) (string, string, error) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	for {
		data, readErr := os.ReadFile(filepath.Join(d, "go.mod"))
		if readErr == nil {
			for line := range strings.SplitSeq(string(data), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "module ") {
					return strings.TrimSpace(strings.TrimPrefix(line, "module")), d, nil
				}
			}
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", "", errors.New("go.mod not found")
		}
		d = parent
	}
}

// resolveExternalPackages parses imported packages referenced in embedded fields,
// adds their struct definitions to the structs map with qualified names (e.g. "route.PaginationInput"),
// and returns the set of qualified type names that have an UnmarshalHeaders method.
//
//nolint:gocognit // Reflection is complex and verbose.
func resolveExternalPackages(
	fset *token.FileSet,
	structs map[string]structDef,
	imports map[string][]string,
	modulePath, moduleRoot string,
) map[string]bool {
	unmarshalTypes := make(map[string]bool)

	// Find all external package aliases referenced in embedded fields.
	needed := make(map[string]bool)
	for _, sd := range structs {
		for _, f := range sd.fields {
			if f.name != "" {
				continue
			}
			typeName := strings.TrimPrefix(f.typeName, "*")
			if idx := strings.IndexByte(typeName, '.'); idx > 0 {
				needed[typeName[:idx]] = true
			}
		}
	}

	for alias := range needed {
		paths, ok := imports[alias]
		if !ok {
			continue
		}
		for _, importPath := range paths {
			if !strings.HasPrefix(importPath, modulePath) {
				continue
			}
			rel := strings.TrimPrefix(importPath, modulePath)
			pkgDir := filepath.Join(moduleRoot, rel)

			files, err := parseDir(fset, pkgDir)
			if err != nil {
				continue
			}

			for name, sd := range collectStructs(files) {
				structs[alias+"."+name] = sd
			}

			// Detect types with an UnmarshalHeaders method.
			for _, file := range files {
				for _, decl := range file.Decls {
					fd, okDecl := decl.(*ast.FuncDecl)
					if !okDecl || fd.Recv == nil || fd.Name.Name != "UnmarshalHeaders" {
						continue
					}
					if len(fd.Recv.List) != 1 {
						continue
					}
					recvType := strings.TrimPrefix(exprToString(fd.Recv.List[0].Type), "*")
					unmarshalTypes[alias+"."+recvType] = true
				}
			}
		}
	}

	return unmarshalTypes
}

// checkerEmbeds maps embed type names with a Check(r) method to their import path.
var checkerEmbeds = map[string]string{
	"AuthenticatedInstanceAdmin":  authPkg,
	"AuthenticatedUser":           authPkg,
	"MaybeAuthenticatedUser":      authPkg,
	"AuthenticatedWorkspaceAdmin": workspacePkg,
	"AuthenticatedWorkspaceUser":  workspacePkg,
	"ValidWorkspace":              workspacePkg,
	"OptionalWorkspace":           workspacePkg,
	"AuthenticatedSaaS":           saasPkg,
}

// authEmbeds is the subset of checkerEmbeds that represent auth types.
// Every route must embed exactly one of these.
var authEmbeds = map[string]string{
	"AuthenticatedInstanceAdmin":  authPkg,
	"AuthenticatedUser":           authPkg,
	"MaybeAuthenticatedUser":      authPkg,
	"AuthenticatedWorkspaceAdmin": workspacePkg,
	"AuthenticatedWorkspaceUser":  workspacePkg,
	"AuthenticatedSaaS":           saasPkg,
}

// findEmbedsByMap returns unqualified type names of embeds present in the given lookup map.
func findEmbedsByMap(embeds []string, imports map[string][]string, lookup map[string]string) []string {
	var found []string
	for _, e := range embeds {
		typeName := strings.TrimPrefix(e, "*")
		alias, name, ok := strings.Cut(typeName, ".")
		if !ok {
			continue
		}
		pkg, ok := lookup[name]
		if ok && slices.Contains(imports[alias], pkg) {
			found = append(found, name)
		}
	}
	return found
}

// findAuthEmbeds returns the auth-related types embedded DIRECTLY at
// the top level of the input struct. Recursive embeds (e.g. the
// `auth.AuthenticatedUser` that `workspace.AuthenticatedWorkspaceUser`
// itself embeds) are intentionally excluded — they would otherwise
// trip the "multiple auth types" guard for any workspace-scoped route
// declared in a file that also imports the `auth` middleware. The
// `error_multi_auth` test fixture still fails correctly because it
// lists both auth types as direct fields.
func findAuthEmbeds(
	inputType string,
	structs map[string]structDef,
	imports map[string][]string,
) []string {
	return findEmbedsByMap(topLevelEmbeds(inputType, structs), imports, authEmbeds)
}

// topLevelEmbeds returns the embed type names declared directly as
// anonymous fields of `inputType`. Unlike the embeds slice produced by
// `lookupStructInfo`, this does NOT recurse — it captures only what
// the developer literally wrote on the input struct, not types pulled
// in transitively through cross-package recursion.
func topLevelEmbeds(inputType string, structs map[string]structDef) []string {
	sd, ok := structs[inputType]
	if !ok {
		return nil
	}
	var embeds []string
	for _, f := range sd.fields {
		if f.name == "" {
			embeds = append(embeds, f.typeName)
		}
	}
	return embeds
}

var inputRouteFuncs = map[string]bool{
	"AddRoute":         true,
	"AddNoOutputRoute": true,
}

var allRouteFuncs = map[string]bool{
	"AddRoute":         true,
	"AddNoOutputRoute": true,
}

// routeFuncName returns the Add*Route function name, or "" if not a route call.
func routeFuncName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		ident, ok := fun.X.(*ast.Ident)
		if ok && ident.Name == "rest" && allRouteFuncs[fun.Sel.Name] {
			return fun.Sel.Name
		}
	case *ast.IndexExpr:
		sel, ok := fun.X.(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		ident, ok := sel.X.(*ast.Ident)
		if ok && ident.Name == "rest" && allRouteFuncs[sel.Sel.Name] {
			return sel.Sel.Name
		}
	}
	return ""
}

func extractCallInfo(call *ast.CallExpr, consts map[string]string, funcs map[string]string) routeInfo {
	info := routeInfo{}
	if len(call.Args) < 5 {
		return info
	}

	domain := resolveStringValue(call.Args[1], consts)
	routePath := resolveStringValue(call.Args[3], consts)

	if routePath != "" && !strings.HasPrefix(routePath, "/") {
		routePath = "/" + routePath
	}
	info.path = "/" + domain + routePath

	info.method = exprToString(call.Args[2])
	info.inputType = extractInputType(call, funcs)
	info.funcName = extractEnclosingFuncName(call, consts)
	return info
}

func extractEnclosingFuncName(_ *ast.CallExpr, _ map[string]string) string {
	return ""
}

func resolveStringValue(expr ast.Expr, consts map[string]string) string {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			s, err := strconv.Unquote(v.Value)
			if err != nil {
				return v.Value
			}
			return s
		}
		return v.Value
	case *ast.Ident:
		if val, ok := consts[v.Name]; ok {
			return val
		}
		return v.Name
	default:
		return fmt.Sprintf("<%T>", expr)
	}
}

// collectFuncInputTypes collects the second parameter type of all functions/methods
// whose signature matches handler patterns (ctx, input) -> (...).
// Returns a map from function/method name to the input type name.
func collectFuncInputTypes(files []*ast.File) map[string]string {
	funcs := make(map[string]string)
	for _, file := range files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Type.Params == nil {
				continue
			}
			params := fd.Type.Params.List
			if len(params) < 2 {
				continue
			}
			funcs[fd.Name.Name] = exprToString(params[1].Type)
		}
	}
	return funcs
}

//nolint:nestif // Reflection is complex and verbose.
func extractInputType(call *ast.CallExpr, funcs map[string]string) string {
	// Try explicit type param: rest.AddRoute[Foo](...).
	if idx, ok := call.Fun.(*ast.IndexExpr); ok {
		return exprToString(idx.Index)
	}
	if len(call.Args) >= 5 {
		// Try handler func literal's second param.
		if funcLit, ok := call.Args[4].(*ast.FuncLit); ok {
			if params := funcLit.Type.Params.List; len(params) >= 2 {
				return exprToString(params[1].Type)
			}
		}
		// Try method/function reference: resolve from collected declarations.
		// A wrapper call (e.g. `gate(r, r.HandleX)`) is resolved from its
		// last argument.
		handler := call.Args[4]
		for {
			wrapper, ok := handler.(*ast.CallExpr)
			if !ok || len(wrapper.Args) == 0 {
				break
			}
			handler = wrapper.Args[len(wrapper.Args)-1]
		}
		handlerName := ""
		switch h := handler.(type) {
		case *ast.SelectorExpr:
			handlerName = h.Sel.Name
		case *ast.Ident:
			handlerName = h.Name
		}
		if handlerName != "" {
			if t, ok := funcs[handlerName]; ok {
				return t
			}
		}
	}
	return ""
}

func exprToString(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.BasicLit:
		return v.Value
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprToString(v.X) + "." + v.Sel.Name
	case *ast.StarExpr:
		return "*" + exprToString(v.X)
	case *ast.ArrayType:
		return "[]" + exprToString(v.Elt)
	default:
		return fmt.Sprintf("<%T>", expr)
	}
}

const (
	authPkg       = "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	workspacePkg  = "busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	saasPkg       = "busypeople.tech/server/internal/pkg/rest/middlewares/saas"
	corsPkg       = "busypeople.tech/server/internal/pkg/rest/middlewares/cors"
	localePkg     = "busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	timeoutPkg    = "busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
	restPkg       = "busypeople.tech/server/internal/pkg/rest"
	resterrorsPkg = "busypeople.tech/server/internal/pkg/rest/resterrors"
	typesPkg      = "busypeople.tech/server/pkg/types"
	muxPkg        = "github.com/gorilla/mux"
)

func generateFile(outFile, pkgName, baseName string, routes []routeInfo) error {
	f := jen.NewFile(pkgName)
	f.HeaderComment("Code generated by go tool inputs; DO NOT EDIT.")

	funcName := "registerRoute_" + baseName

	var stmts []jen.Code
	for _, r := range routes {
		if r.hasInput {
			stmts = append(stmts,
				jen.Id("s").Dot("RegisterInputParser").Call(
					jen.Lit(r.path),
					methodQual(r.method),
					jen.Func().Params(
						jen.Id("r").Op("*").Qual("net/http", "Request"),
						jen.Id("decodeBody").Bool(),
					).Params(jen.Any(), jen.Error()).Block(
						genParserBody(r)...,
					),
				),
			)
		}
		stmts = append(stmts, genRegisterPathHeaders(r))
	}

	f.Func().Id(funcName).Params(
		jen.Id("s").Op("*").Qual(restPkg, "Server"),
	).Block(stmts...)

	f.Empty()

	f.Func().Id("init").Params().Block(
		jen.Qual(restPkg, "OnInit").Call(jen.Id(funcName)),
	)

	return f.Save(outFile)
}

func genRegisterPathHeaders(r routeInfo) jen.Code {
	if len(r.inHeaders) == 0 && len(r.outHeaders) == 0 {
		return nil
	}
	return jen.Qual(corsPkg, "RegisterPathHeaders").Call(
		jen.Lit(r.path),
		methodQual(r.method),
		stringSliceLit(r.inHeaders),
		stringSliceLit(r.outHeaders),
	)
}

// methodQual converts an AST method expression (e.g. "http.MethodGet") to a jen qualifier.
func methodQual(method string) jen.Code {
	if _, after, ok := strings.CutLast(method, "."); ok {
		return jen.Qual("net/http", after)
	}
	return jen.Lit(method)
}

func stringSliceLit(ss []string) jen.Code {
	if len(ss) == 0 {
		return jen.Nil()
	}
	var items []jen.Code
	for _, s := range ss {
		items = append(items, jen.Lit(s))
	}
	return jen.Index().String().Values(items...)
}

func genCheckerCall(typeName string) jen.Code {
	return jen.If(
		jen.Err().Op(":=").Id("input").Dot(typeName).Dot("Check").Call(jen.Id("r")),
		jen.Err().Op("!=").Nil(),
	).Block(
		jen.If(
			jen.List(jen.Id("restErr"), jen.Id("ok")).
				Op(":=").
				Qual("errors", "AsType").
				Types(jen.Op("*").Qual(resterrorsPkg, "Error")).
				Call(jen.Err()),
			jen.Id("ok"),
		).Block(
			jen.Return(jen.Nil(), jen.Id("restErr")),
		),
		jen.Return(jen.Nil(), jen.Qual(resterrorsPkg, "NewServer").Call()),
	)
}

func genParserBody(r routeInfo) []jen.Code {
	var stmts []jen.Code

	stmts = append(
		stmts,
		jen.Id("ctx").Op(":=").Qual(timeoutPkg, "GetReadContext").Call(jen.Id("r").Dot("Context").Call()),
	)

	stmts = append(stmts, jen.Id("loc").Op(":=").Qual(localePkg, "Get").Call(jen.Id("ctx")))

	stmts = append(stmts, jen.Var().Id("input").Id(r.inputType))

	// Parse header/path/query fields first so checker embeds can use them.
	for _, f := range r.fields {
		if f.tag != "" {
			stmts = append(stmts, genFieldParser(f))
		}
	}

	// Call Check() on all checker embeds (auth + workspace).
	for _, checker := range r.checkerEmbeds {
		stmts = append(stmts, genCheckerCall(checker))
	}

	stmts = append(stmts, jen.If(jen.Id("decodeBody")).Block(
		jen.If(
			jen.Err().Op(":=").Qual("encoding/json", "NewDecoder").Call(
				jen.Id("r").Dot("Body"),
			).Dot("Decode").Call(jen.Op("&").Id("input")),
			jen.Err().Op("!=").Nil(),
		).Block(
			jen.Return(jen.Nil(), jen.Qual(resterrorsPkg, "NewInvalidRequest").Call(
				jen.Qual("fmt", "Sprintf").Call(
					jen.Lit("%s: %s"),
					jen.Id("loc").Dot("Get").Call(jen.Lit("failed to parse JSON body")),
					jen.Err().Dot("Error").Call(),
				),
			)),
		),
	))

	// Apply transforms for json-only fields (no source tag).
	for _, f := range r.fields {
		if f.tag == "" && len(f.transforms) > 0 {
			stmts = append(stmts, genTransformStatements(f)...)
		}
	}

	for _, e := range r.unmarshalEmbeds {
		// Use explicit field access (e.g. input.PaginationInput.UnmarshalHeaders)
		// to avoid ambiguity when multiple embeds define the same method.
		typeName := strings.TrimPrefix(e, "*")
		if idx := strings.LastIndexByte(typeName, '.'); idx >= 0 {
			typeName = typeName[idx+1:]
		}
		stmts = append(stmts,
			jen.If(jen.Err().Op(":=").Id("input").Dot(typeName).Dot("UnmarshalHeaders").Call(
				jen.Id("ctx"),
			), jen.Err().Op("!=").Nil()).Block(
				jen.Return(jen.Nil(), jen.Err()),
			),
		)
	}

	stmts = append(stmts,
		jen.If(
			jen.Err().Op(":=").Qual(restPkg, "Validator").Dot("Struct").Call(jen.Op("&").Id("input")),
			jen.Err().Op("!=").Nil(),
		).Block(
			jen.Return(jen.Nil(), jen.Qual(resterrorsPkg, "NewFromValidateInput").Call(
				jen.Id("ctx"),
				jen.Err(),
			)),
		),
		jen.Return(jen.Id("input"), jen.Nil()),
	)
	return stmts
}

func genFieldParser(f fieldInfo) jen.Code {
	stmts := fieldParseCode(f)
	stmts = append(stmts, genTransformStatements(f)...)
	if strings.HasPrefix(f.typeName, "[]") {
		return jen.If(
			jen.Id("raw").Op(":=").Add(sliceFieldGetter(f)),
			jen.Len(jen.Id("raw")).Op(">").Lit(0),
		).Block(stmts...)
	}
	ifBlock := jen.If(
		jen.Id("raw").Op(":=").Add(fieldGetter(f)),
		jen.Id("raw").Op("!=").Lit(""),
	).Block(stmts...)
	switch {
	case f.defaultValue == "":
	case f.typeName == typeString:
		ifBlock = ifBlock.Else().Block(
			jen.Id("input").Dot(f.name).Op("=").Lit(f.defaultValue),
		)
	default:
		// Non-string defaults go through the field's own parsing, so
		// `default:"3"` on an int32 yields 3, not the string "3".
		ifBlock = ifBlock.Else().Block(
			append([]jen.Code{jen.Id("raw").Op(":=").Lit(f.defaultValue)}, stmts...)...,
		)
	}
	return ifBlock
}

type transformFunc func(f fieldInfo) []jen.Code

var transformFuncs = map[string]transformFunc{
	"lowercase":  genTransformLowercase,
	"trimSpaces": genTransformTrimSpaces,
}

func genTransformStatements(f fieldInfo) []jen.Code {
	var stmts []jen.Code
	for _, t := range f.transforms {
		if fn, ok := transformFuncs[t]; ok {
			stmts = append(stmts, fn(f)...)
		}
	}
	return stmts
}

func genTransformLowercase(f fieldInfo) []jen.Code {
	if f.typeName != typeString {
		return []jen.Code{
			jen.Return(jen.Nil(), jen.Qual(resterrorsPkg, "NewServer").Call(
				jen.Lit(fmt.Sprintf("transform lowercase is not supported on non-string field %s", f.name)),
			)),
		}
	}
	return []jen.Code{
		jen.Id("input").Dot(f.name).Op("=").Qual("strings", "ToLower").Call(jen.Id("input").Dot(f.name)),
	}
}

func genTransformTrimSpaces(f fieldInfo) []jen.Code {
	if f.typeName != typeString {
		return []jen.Code{
			jen.Return(jen.Nil(), jen.Qual(resterrorsPkg, "NewServer").Call(
				jen.Lit(fmt.Sprintf("transform trimSpaces is not supported on non-string field %s", f.name)),
			)),
		}
	}
	return []jen.Code{
		jen.Id("input").Dot(f.name).Op("=").Qual("strings", "TrimSpace").Call(jen.Id("input").Dot(f.name)),
	}
}

func fieldGetter(f fieldInfo) jen.Code {
	switch f.tag {
	case "query":
		return jen.Id("r").Dot("URL").Dot("Query").Call().Dot("Get").Call(jen.Lit(f.tagValue))
	case "header":
		return jen.Id("r").Dot("Header").Dot("Get").Call(jen.Lit(f.tagValue))
	case "path":
		return jen.Qual(muxPkg, "Vars").Call(jen.Id("r")).Index(jen.Lit(f.tagValue))
	default:
		return jen.Lit("")
	}
}

func sliceFieldGetter(f fieldInfo) jen.Code {
	switch f.tag {
	case "query":
		return jen.Id("r").Dot("URL").Dot("Query").Call().Index(jen.Lit(f.tagValue))
	default:
		return jen.Lit("")
	}
}

func sliceParseCode(f fieldInfo) []jen.Code {
	elemType := strings.TrimPrefix(f.typeName, "[]")

	if elemType == typeString {
		return []jen.Code{jen.Id("input").Dot(f.name).Op("=").Id("raw")}
	}

	parseCall, cast := sliceElemParseExpr(elemType)
	if parseCall == nil {
		return []jen.Code{
			jen.Comment(fmt.Sprintf("TODO: unsupported slice element type %s for field %s", elemType, f.name)),
		}
	}

	assign := jen.Id("v")
	if cast != nil {
		assign = cast.Call(jen.Id("v"))
	}

	return []jen.Code{
		jen.Id("parsed").Op(":=").Make(jen.Index().Add(sliceElemTypeCode(elemType)), jen.Len(jen.Id("raw"))),
		jen.For(jen.List(jen.Id("i"), jen.Id("s")).Op(":=").Range().Id("raw")).Block(
			jen.List(jen.Id("v"), jen.Err()).Op(":=").Add(parseCall),
			jen.If(jen.Err().Op("!=").Nil()).Block(
				jen.Return(jen.Nil(), jen.Qual("fmt", "Errorf").Call(
					jen.Lit("field "+f.name+"[%d]: %w"), jen.Id("i"), jen.Err(),
				)),
			),
			jen.Id("parsed").Index(jen.Id("i")).Op("=").Add(assign),
		),
		jen.Id("input").Dot(f.name).Op("=").Id("parsed"),
	}
}

// sliceElemParseExpr returns the parse call (using "s" as input variable) and optional cast for a scalar type.
// Returns (nil, nil) for unsupported types.
func sliceElemParseExpr(elemType string) (jen.Code, *jen.Statement) {
	switch elemType {
	case "bool":
		return jen.Qual("strconv", "ParseBool").Call(jen.Id("s")), nil
	case "int", "int8", "int16", "int32", "int64":
		bits := typeBits(elemType)
		return jen.Qual("strconv", "ParseInt").Call(jen.Id("s"), jen.Lit(10), jen.Lit(bits)), jen.Id(elemType)
	case "uint", "uint8", "uint16", "uint32", "uint64":
		bits := typeBits(elemType)
		return jen.Qual("strconv", "ParseUint").Call(jen.Id("s"), jen.Lit(10), jen.Lit(bits)), jen.Id(elemType)
	case typeFloat32:
		return jen.Qual("strconv", "ParseFloat").Call(jen.Id("s"), jen.Lit(32)), jen.Id(elemType)
	case "float64":
		return jen.Qual("strconv", "ParseFloat").Call(jen.Id("s"), jen.Lit(64)), nil
	case typeIDV7:
		return jen.Qual(typesPkg, "NewIDV7").Call(jen.Id("s")), nil
	case typeNullIDV7:
		return jen.Qual(typesPkg, "NewNullIDV7").Call(jen.Op("&").Id("s")), nil
	default:
		return nil, nil
	}
}

// sliceElemTypeCode returns the jen type code for a slice element type name.
func sliceElemTypeCode(typeName string) jen.Code {
	switch typeName {
	case typeIDV7:
		return jen.Qual(typesPkg, "IDV7")
	case typeNullIDV7:
		return jen.Qual(typesPkg, "NullIDV7")
	default:
		return jen.Id(typeName)
	}
}

// supportedFieldTypes lists the types that the code generator can parse from query/header/path sources.
//
// `*bool` is supported alongside `bool` to express tri-state filters
// (absent / true / false). `*time.Time` is likewise supported to
// express an optional timestamp query param (absent ⇒ nil); both
// `time.Time` and `*time.Time` are parsed as RFC3339. Other pointer
// types are intentionally not supported — use the relevant Null* type
// instead.
var supportedFieldTypes = map[string]bool{
	typeString: true, "bool": true, "*bool": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	typeFloat32: true, "float64": true,
	typeTime: true, typePtrTime: true,
	typeIDV7: true, typeNullIDV7: true,
}

// checkUnsupportedFieldTypes returns an error if any tagged field uses an unsupported type.
func checkUnsupportedFieldTypes(inputType string, fields []fieldInfo, relFile, method, path string) error {
	for _, f := range fields {
		if f.tag == "" {
			continue
		}
		typeName := f.typeName
		if after, ok := strings.CutPrefix(typeName, "[]"); ok {
			typeName = after
		}
		if !supportedFieldTypes[typeName] {
			hint := ""
			if after, ok := strings.CutPrefix(f.typeName, "*"); ok {
				hint = fmt.Sprintf("\n  Hint: use the non-pointer equivalent (e.g. %s instead of %s)",
					after, f.typeName)
			}
			return fmt.Errorf(
				"error in %s: route [%s %s] field %q in struct %q has unsupported type %q for %s source%s",
				relFile, method, path, f.name, inputType, f.typeName, f.tag, hint,
			)
		}
	}
	return nil
}

func fieldParseCode(f fieldInfo) []jen.Code {
	if strings.HasPrefix(f.typeName, "[]") {
		return sliceParseCode(f)
	}
	switch f.typeName {
	case typeString:
		return []jen.Code{jen.Id("input").Dot(f.name).Op("=").Id("raw")}
	case "bool":
		return parseWithErrCheck(f, jen.Qual("strconv", "ParseBool").Call(jen.Id("raw")), nil)
	case "*bool":
		// Tri-state: absent param → nil, "true"/"false" → &true/&false.
		// The surrounding `if raw := ... ; raw != "" { ... }` guard in the
		// generated parser already filters absent params, so we land
		// here only when the caller explicitly sent a value.
		return []jen.Code{
			jen.List(jen.Id("v"), jen.Err()).Op(":=").Qual("strconv", "ParseBool").Call(jen.Id("raw")),
			jen.If(jen.Err().Op("!=").Nil()).Block(
				jen.Return(jen.Nil(), jen.Qual("fmt", "Errorf").Call(
					jen.Lit("field "+f.name+": %w"), jen.Err(),
				)),
			),
			jen.Id("input").Dot(f.name).Op("=").Op("&").Id("v"),
		}
	case "int", "int8", "int16", "int32", "int64":
		bits := typeBits(f.typeName)
		return parseWithErrCheck(f,
			jen.Qual("strconv", "ParseInt").Call(jen.Id("raw"), jen.Lit(10), jen.Lit(bits)),
			jen.Id(f.typeName),
		)
	case "uint", "uint8", "uint16", "uint32", "uint64":
		bits := typeBits(f.typeName)
		return parseWithErrCheck(f,
			jen.Qual("strconv", "ParseUint").Call(jen.Id("raw"), jen.Lit(10), jen.Lit(bits)),
			jen.Id(f.typeName),
		)
	case typeFloat32, "float64":
		bits := 64
		if f.typeName == typeFloat32 {
			bits = 32
		}
		return parseWithErrCheck(f,
			jen.Qual("strconv", "ParseFloat").Call(jen.Id("raw"), jen.Lit(bits)),
			jen.Id(f.typeName),
		)
	case typeTime:
		return parseWithErrCheck(f,
			jen.Qual("time", "Parse").Call(jen.Qual("time", "RFC3339"), jen.Id("raw")), nil)
	case typePtrTime:
		// Optional timestamp: absent param → nil, RFC3339 value → &t.
		// The surrounding `if raw := ... ; raw != "" { ... }` guard already
		// filters absent params, so we only land here on an explicit value.
		return []jen.Code{
			jen.List(jen.Id("v"), jen.Err()).Op(":=").Qual("time", "Parse").Call(
				jen.Qual("time", "RFC3339"), jen.Id("raw")),
			jen.If(jen.Err().Op("!=").Nil()).Block(
				jen.Return(jen.Nil(), jen.Qual("fmt", "Errorf").Call(
					jen.Lit("field "+f.name+": %w"), jen.Err(),
				)),
			),
			jen.Id("input").Dot(f.name).Op("=").Op("&").Id("v"),
		}
	case typeIDV7:
		return parseWithErrCheck(f, jen.Qual(typesPkg, "NewIDV7").Call(jen.Id("raw")), nil)
	case typeNullIDV7:
		return parseWithErrCheck(f, jen.Qual(typesPkg, "NewNullIDV7").Call(jen.Op("&").Id("raw")), nil)
	default:
		return []jen.Code{jen.Comment(fmt.Sprintf("TODO: unsupported type %s for field %s", f.typeName, f.name))}
	}
}

// parseWithErrCheck generates: v, err := <call>; if err != nil { return ... }; input.<field> = v (or cast(v)).
func parseWithErrCheck(f fieldInfo, call jen.Code, cast *jen.Statement) []jen.Code {
	assign := jen.Id("v")
	if cast != nil {
		assign = cast.Call(jen.Id("v"))
	}
	return []jen.Code{
		jen.List(jen.Id("v"), jen.Err()).Op(":=").Add(call),
		jen.If(jen.Err().Op("!=").Nil()).Block(
			jen.Return(jen.Nil(), jen.Qual("fmt", "Errorf").Call(jen.Lit("field "+f.name+": %w"), jen.Err())),
		),
		jen.Id("input").Dot(f.name).Op("=").Add(assign),
	}
}

// extractHeaderNames returns canonical header names from input fields with tag == "header".
func extractHeaderNames(fields []fieldInfo) []string {
	var hdrs []string
	for _, f := range fields {
		if f.tag == "header" {
			hdrs = append(hdrs, http.CanonicalHeaderKey(f.tagValue))
		}
	}
	return hdrs
}

// extractResponseHeaders parses WithResponse option calls to find response schema types
// and extracts their header tag values.
func extractResponseHeaders(call *ast.CallExpr, structs map[string]structDef) []string {
	var hdrs []string
	// Options start at arg index 5 (s, domain, method, path, handler, options...).
	for i := 5; i < len(call.Args); i++ {
		optCall, ok := call.Args[i].(*ast.CallExpr)
		if !ok {
			continue
		}
		// Match route.WithResponse(status, schema, desc).
		sel, ok := optCall.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "WithResponse" {
			continue
		}
		if len(optCall.Args) < 2 {
			continue
		}
		typeName := responseSchemaType(optCall.Args[1])
		if typeName == "" {
			continue
		}
		hdrs = append(hdrs, structHeaderNames(typeName, structs)...)
	}
	return hdrs
}

// responseSchemaType extracts the type name from a WithResponse schema argument.
// Handles: &Type{}, (*Type)(nil), nil.
func responseSchemaType(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.UnaryExpr:
		// &Type{}
		if v.Op.String() == "&" {
			if cl, ok := v.X.(*ast.CompositeLit); ok {
				return exprToString(cl.Type)
			}
		}
	case *ast.CallExpr:
		// (*Type)(nil) — type conversion
		if paren, ok := v.Fun.(*ast.ParenExpr); ok {
			return strings.TrimPrefix(exprToString(paren.X), "*")
		}
	}
	return ""
}

// structHeaderNames returns canonical header names from a struct's fields.
func structHeaderNames(typeName string, structs map[string]structDef) []string {
	sd, ok := structs[typeName]
	if !ok {
		return nil
	}
	var hdrs []string
	for _, f := range sd.fields {
		if f.name == "" {
			// Embedded — recurse.
			hdrs = append(hdrs, structHeaderNames(strings.TrimPrefix(f.typeName, "*"), structs)...)
			continue
		}
		tags := reflect.StructTag(f.tag)
		if v := tags.Get("header"); v != "" {
			hdrs = append(hdrs, http.CanonicalHeaderKey(v))
		}
	}
	return hdrs
}

// typeBits returns the size to parse a number of this type with. For int and
// uint it is 0, which strconv reads as their own size: 64 would let through,
// on a 32-bit platform, a number that the conversion then cuts.
func typeBits(typeName string) int {
	for _, b := range []struct {
		suffix string
		bits   int
	}{
		{"8", 8}, {"16", 16}, {"32", 32}, {"64", 64},
	} {
		if strings.HasSuffix(typeName, b.suffix) {
			return b.bits
		}
	}
	return 0
}
