package mcpserver

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// requestBody reads body as the request body of the REST operation a
// configure tool mirrors, whose body type is T. It is checked with the schema
// and validator huma checks that operation's body with, so a tool refuses
// exactly what REST refuses with 422, for the same reasons.
func requestBody[T any](body map[string]any) (T, error) {
	var out T
	registry := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	schema := registry.Schema(reflect.TypeFor[T](), true, "")
	path := huma.NewPathBuffer([]byte{}, 0)
	path.Push("body")
	res := &huma.ValidateResult{}
	huma.Validate(registry, schema, path, huma.ModeWriteToServer, body, res)
	if len(res.Errors) > 0 {
		problems := make([]string, len(res.Errors))
		for i, err := range res.Errors {
			problems[i] = err.Error()
		}
		return out, fmt.Errorf("nothing was changed: validation failed: %s", strings.Join(problems, "; "))
	}

	raw, err := json.Marshal(body)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		return out, fmt.Errorf("nothing was changed: %v", err)
	}
	return out, nil
}

// asJSON is v as REST's response body carries it.
func asJSON(v any) map[string]any {
	var m map[string]any
	raw, _ := json.Marshal(v)
	_ = json.Unmarshal(raw, &m)
	return m
}

// jsonList is a list of objects a tool was given as REST decodes a list in a
// request body, for requestBody to check.
func jsonList(items []map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}
