// Package main writes the OpenAPI document of the REST API without running
// the server: it builds the server's dependency graph, which registers
// every route, but never starts it, so nothing connects to the database,
// the cache, the broker or the network. `make api-client` writes it in
// pkg/api, as YAML and as compact JSON in the same order, and generates the
// Go client of pkg/api from it.
package main

import (
	"flag"
	"fmt"
	"os"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/cmd/server/app"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/yamljson"
)

func main() {
	out := flag.String("o", "", "the file to write the document to, in YAML (standard output when empty)")
	jsonOut := flag.String("json", "", "a file to also write the document to, as compact JSON in the same order")
	version := flag.String("version", "routes", "the document's info.version: pkg/api's Version")
	flag.Parse()
	if err := run(*out, *jsonOut, *version); err != nil {
		fmt.Fprintf(os.Stderr, "specs: %s\n", err)
		os.Exit(1)
	}
}

// placeholderEnv is the only configuration the graph is built with: the
// environment is cleared first, so that the document does not depend on
// the machine it is written on. None of these values is ever used to
// connect: the application is never started.
var placeholderEnv = map[string]string{
	// 32 zero bytes, in base64.
	"SETTINGS_KEY":     "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	"BROKER_NAMESPACE": "busypeople.example",
	"REST_PUBLIC_URL":  "https://busypeople.example",
	"WEB_PUBLIC_URL":   "https://busypeople.example",
	// Only what keeps a route out of the document.
	"LOG_LEVEL": "warn",
}

// run builds the route tree and writes its OpenAPI document to out, and to
// jsonOut as JSON when set, version as its info.version.
func run(out, jsonOut, version string) error {
	os.Clearenv()
	for key, value := range placeholderEnv {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	var server *rest.Server
	// No logs: they go to the standard output, where the document may go too.
	// What makes the graph fail is returned by Err.
	fxApp := fx.New(append(app.Server(false), fx.Decorate(zap.NewNop), fx.Populate(&server))...)
	if err := fxApp.Err(); err != nil {
		return fmt.Errorf("failed to build the routes: %w", err)
	}
	doc, err := server.OpenAPISpecs(i18n.DefaultLocale, version, "https://busypeople.example")
	if err != nil {
		return fmt.Errorf("failed to render the document: %w", err)
	}
	if jsonOut != "" {
		data, errJSON := yamljson.Convert(doc)
		if errJSON != nil {
			return fmt.Errorf("failed to convert the document to JSON: %w", errJSON)
		}
		//nolint:gosec // A document to commit, read by everyone.
		if errJSON = os.WriteFile(jsonOut, append(data, '\n'), 0o644); errJSON != nil {
			return errJSON
		}
	}
	if out == "" {
		_, err = os.Stdout.Write(doc)
		return err
	}
	return os.WriteFile(out, doc, 0o644) //nolint:gosec // A document to commit, read by everyone.
}
