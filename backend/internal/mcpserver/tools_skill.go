package mcpserver

import (
	"context"

	"launchbay/internal/service"
	"launchbay/internal/skill"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getSkillInput struct{}

type skillFile struct {
	Path    string `json:"path" jsonschema:"where the file goes, relative to the skill's directory"`
	Content string `json:"content"`
}

type getSkillOutput struct {
	Name    string      `json:"name"`
	Version string      `json:"version"`
	Files   []skillFile `json:"files"`
}

func getSkill(deps Dependencies) mcp.ToolHandlerFor[getSkillInput, getSkillOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, _ getSkillInput) (*mcp.CallToolResult, getSkillOutput, error) {
		out := getSkillOutput{Name: skill.Name, Version: deps.Version, Files: []skillFile{}}
		if _, _, err := authorize(ctx, req, service.ScopeRead); err != nil {
			return nil, out, err
		}
		for _, f := range skill.Files(deps.Version) {
			out.Files = append(out.Files, skillFile{Path: f.Path, Content: f.Content})
		}
		return nil, out, nil
	}
}

type getGuideInput struct {
	Topic string `json:"topic" jsonschema:"the guide to read, such as step-sequences"`
}

type getGuideOutput struct {
	Topic string `json:"topic"`
	// Version is the installation's version now. The skill's frontmatter
	// records the one it was installed from; when they differ, the skill is
	// out of date.
	Version string `json:"version"`
	Content string `json:"content"`
}

func getGuide(deps Dependencies) mcp.ToolHandlerFor[getGuideInput, getGuideOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getGuideInput) (*mcp.CallToolResult, getGuideOutput, error) {
		out := getGuideOutput{Topic: in.Topic, Version: deps.Version}
		if _, _, err := authorize(ctx, req, service.ScopeRead); err != nil {
			return nil, out, err
		}
		content, err := skill.Guide(in.Topic)
		if err != nil {
			return nil, out, err
		}
		out.Content = content
		return nil, out, nil
	}
}
