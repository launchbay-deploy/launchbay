// Command copyguides copies the human docs that serve as guides into the
// skill package, where go:embed can reach them. go:embed cannot read outside
// the module, and docs/ sits above backend/.
//
// Run it through go generate from backend/:
//
//	go generate ./internal/skill
//
// CI runs it and fails when the result differs from what is committed.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// guides maps each get_guide topic to the doc it is, relative to docs/.
// Adding a topic is adding a line here and running go generate.
var guides = map[string]string{
	"step-sequences":          "step-sequences.md",
	"step-types":              "step-types.md",
	"deployment-requirements": "deployment-requirements.md",
	"dimension-groups":        "dimension-groups.md",
	"target-variables":        "target-variables.md",
	"rollouts":                "rollouts.md",
}

func main() {
	docs := flag.String("docs", "../../../docs", "the repository's docs directory")
	out := flag.String("out", "guides", "the directory to write the guides to")
	flag.Parse()

	if err := run(*docs, *out); err != nil {
		fmt.Fprintln(os.Stderr, "copyguides:", err)
		os.Exit(1)
	}
}

func run(docs, out string) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	// A topic that was removed must not linger as a stale copy.
	existing, err := filepath.Glob(filepath.Join(out, "*.md"))
	if err != nil {
		return err
	}
	for _, path := range existing {
		if _, ok := guides[strings.TrimSuffix(filepath.Base(path), ".md")]; !ok {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}

	for topic, doc := range guides {
		content, err := os.ReadFile(filepath.Join(docs, doc))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, topic+".md"), content, 0o644); err != nil {
			return err
		}
	}
	return nil
}
