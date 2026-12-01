// Command openapi writes the API's OpenAPI document to stdout or a file.
//
// It builds the real route table with nil dependencies, so it needs no
// database, bucket, NATS connection or GitHub app — just the code. That is what
// lets CI regenerate the frontend client and fail on drift without standing up
// the stack.
//
//	go run ./cmd/openapi -o frontend/openapi.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"launchbay/internal/api"
	"launchbay/internal/buildinfo"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
)

func main() {
	out := flag.String("o", "-", "output file, or - for stdout")
	format := flag.String("format", "json", "output format: json or yaml")
	title := flag.String("title", "LaunchBay API", "API title recorded in the document")
	flag.Parse()

	// Always the unstamped version, never the build's: the checked-in
	// document is diffed against this output in CI, and must not change from
	// release to release. The running server reports its real version.
	doc, err := document(*title, buildinfo.Unstamped, *format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi: %v\n", err)
		os.Exit(1)
	}

	if *out == "-" {
		if _, err := os.Stdout.Write(doc); err != nil {
			fmt.Fprintf(os.Stderr, "openapi: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if err := os.WriteFile(*out, doc, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "openapi: %v\n", err)
		os.Exit(1)
	}
}

// document builds the route table and renders its OpenAPI description.
func document(title, version, format string) ([]byte, error) {
	root := humachi.New(chi.NewMux(), api.NewHumaConfig(title, version))
	api.Register(root, huma.NewGroup(root, api.V1Prefix), api.NilHandlers())

	switch format {
	case "json":
		// Indented so the checked-in file diffs readably when routes change.
		return json.MarshalIndent(root.OpenAPI(), "", "  ")
	case "yaml":
		return root.OpenAPI().YAML()
	default:
		return nil, fmt.Errorf("unknown format %q: want json or yaml", format)
	}
}
