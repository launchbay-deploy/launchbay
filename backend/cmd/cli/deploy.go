package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var (
	deployTargets []string
	forceReason   string
)

// newDeployCmd starts a deploy of a version to one deploy target, as
// POST .../deploys does. With --force-reason it forces the deploy past the
// application's deployment requirements, on an application that allows it.
func newDeployCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy a version to a deploy target",
		RunE:  runDeploy,
	}
	cmd.Flags().StringVar(&apiURL, "api-url", "http://localhost:8080", "LaunchBay API URL")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "API key for authentication")
	cmd.Flags().StringVar(&versionID, "version-id", "", "Version ID")
	cmd.Flags().StringArrayVar(&deployTargets, "target", nil, "A dimension value of the deploy target, as dimension=value; repeat for each dimension")
	cmd.Flags().StringVar(&forceReason, "force-reason", "", "Force the deploy past the deployment requirements that refuse it, recording this reason. Only on an application that allows forced deploys")
	cmd.MarkFlagRequired("api-key")
	cmd.MarkFlagRequired("version-id")
	return cmd
}

func runDeploy(cmd *cobra.Command, args []string) error {
	targets, err := parseTargets(deployTargets)
	if err != nil {
		return err
	}
	lookup, err := lookupVersion()
	if err != nil {
		return err
	}

	body, err := json.Marshal(deployRequestBody(versionID, targets, forceReason))
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/api/v1/organizations/%s/application-groups/%s/applications/%s/deploys",
		apiURL, lookup.OrganizationID, lookup.AppGroupID, lookup.ApplicationID)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("deploy failed with status %d: %s", resp.StatusCode, string(respBody))
	}

	var created struct {
		Deploy struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Forced *struct {
				DeploymentRules []string `json:"deployment_rules"`
			} `json:"forced"`
		} `json:"deploy"`
	}
	if err := json.Unmarshal(respBody, &created); err != nil {
		return err
	}
	fmt.Printf("Started deploy %s (%s)\n", created.Deploy.ID, created.Deploy.Status)
	if created.Deploy.Forced != nil {
		fmt.Printf("Forced past deployment rules: %s\n", strings.Join(created.Deploy.Forced.DeploymentRules, ", "))
	}
	return nil
}

// parseTargets reads dimension=value pairs into a deploy target.
func parseTargets(pairs []string) (map[string]string, error) {
	targets := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		dimension, value, ok := strings.Cut(pair, "=")
		if !ok || dimension == "" {
			return nil, fmt.Errorf("--target %q: expected dimension=value", pair)
		}
		if _, seen := targets[dimension]; seen {
			return nil, fmt.Errorf("--target: %q is given more than once", dimension)
		}
		targets[dimension] = value
	}
	return targets, nil
}

type deployForce struct {
	Reason string `json:"reason"`
}

type deployRequest struct {
	VersionID string            `json:"version_id"`
	Targets   map[string]string `json:"targets"`
	Force     *deployForce      `json:"force,omitempty"`
}

// deployRequestBody is the body of POST .../deploys, carrying a force only
// when there is a reason for one.
func deployRequestBody(versionID string, targets map[string]string, forceReason string) deployRequest {
	body := deployRequest{VersionID: versionID, Targets: targets}
	if forceReason != "" {
		body.Force = &deployForce{Reason: forceReason}
	}
	return body
}
