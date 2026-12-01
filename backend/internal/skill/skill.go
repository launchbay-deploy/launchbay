// Package skill holds the launchbay skill a connected app installs, and the
// guides it reads through get_guide. See adr/mcp-skill/skill-delivery.md.
//
// The skill's source is launchbay/, kept here and embedded as is. The guides
// are copies of docs in the repository's docs/ directory, made by go generate
// (see copyguides); never edit them here.
package skill

//go:generate go run ./copyguides

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Name is the skill's name, and the directory it is installed into.
const Name = "launchbay"

// versionPlaceholder is replaced, wherever it appears in the skill's files,
// with the version of the installation that served them.
const versionPlaceholder = "{{LAUNCHBAY_VERSION}}"

//go:embed all:launchbay
var skillFS embed.FS

//go:embed guides/*.md
var guidesFS embed.FS

// File is one of the skill's files: its path relative to the skill's
// directory, and its contents.
type File struct {
	Path    string
	Content string
}

// Files returns the skill's files as served by an installation at version,
// sorted by path.
func Files(version string) []File {
	var files []File
	err := fs.WalkDir(skillFS, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := skillFS.ReadFile(p)
		if err != nil {
			return err
		}
		files = append(files, File{
			Path:    strings.TrimPrefix(p, Name+"/"),
			Content: strings.ReplaceAll(string(content), versionPlaceholder, version),
		})
		return nil
	})
	if err != nil {
		// The files are embedded at build time; failing to read them is a
		// broken build, not something a caller can handle.
		panic(fmt.Sprintf("reading the embedded skill: %v", err))
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// Topics returns the topics Guide knows, sorted.
func Topics() []string {
	entries, err := guidesFS.ReadDir("guides")
	if err != nil {
		panic(fmt.Sprintf("reading the embedded guides: %v", err))
	}
	topics := make([]string, 0, len(entries))
	for _, e := range entries {
		topics = append(topics, strings.TrimSuffix(e.Name(), path.Ext(e.Name())))
	}
	sort.Strings(topics)
	return topics
}

// Guide returns the guide for topic, or an error listing the topics there are.
func Guide(topic string) (string, error) {
	for _, t := range Topics() {
		if t == topic {
			content, err := guidesFS.ReadFile("guides/" + t + ".md")
			if err != nil {
				return "", err
			}
			return string(content), nil
		}
	}
	return "", fmt.Errorf("unknown topic %q; the topics are: %s", topic, strings.Join(Topics(), ", "))
}
