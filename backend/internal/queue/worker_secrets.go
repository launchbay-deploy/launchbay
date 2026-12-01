package queue

import (
	"context"
	"fmt"

	"launchbay/ent"
	"launchbay/internal/execution"
	"launchbay/internal/repository"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"
	"launchbay/internal/util"
)

// maskingDeployLogger hides resolved secret values in everything a step writes
// to the deploy log. It wraps the real logger for the duration of one step,
// because a handler writes to the logger directly: the GitHub Actions step
// streams the workflow's own output through it, and that output can quote what
// it was given. See adr/secrets/satellite-side-resolution.md.
type maskingDeployLogger struct {
	inner  execution.DeployLogger
	masker *secretref.Masker
}

func (m *maskingDeployLogger) WriteLine(ctx context.Context, line string) error {
	return m.inner.WriteLine(ctx, m.masker.Mask(line))
}

func (m *maskingDeployLogger) WriteLines(ctx context.Context, lines []string) error {
	return m.inner.WriteLines(ctx, m.masker.MaskLines(lines))
}

func (m *maskingDeployLogger) Flush(ctx context.Context) error { return m.inner.Flush(ctx) }

// resolveWorkerRunSecrets turns the placeholder tokens a stdlib step will run
// with into values, and returns the config and variables to run with plus a
// masker for everything the step emits.
//
// A token reaches the step either in its config, where a {{ secrets.NAME }}
// was, or through the variables, as a secret-valued target variable's value
// that {{ vars.NAME }} renders. Which tokens the step uses is decided on the
// config as rendered with the variables, so a secret-valued target variable
// the step does not read is not resolved. The tokens are replaced wherever
// they are, config and variables alike; the deploy's own variables are not
// modified.
//
// Only this process holds these values, only while the step runs, and they are
// never written anywhere: the ADR allows a centralized value inside a
// worker-run step and nowhere else. A token whose backend only a satellite can
// reach is an error here rather than a value, which is what the save-time rule
// exists to prevent reaching production.
func (w *ExecuteStepWorker) resolveWorkerRunSecrets(
	ctx context.Context,
	orgID int,
	org *ent.Organization,
	refs []secretref.DeployReference,
	stepConfig map[string]interface{},
	variables map[string]interface{},
) (map[string]interface{}, map[string]interface{}, *secretref.Masker, error) {
	// A config that does not render is the executor's to report, as it
	// renders the same config with the same variables; the tokens are then
	// looked for in the config as it is.
	used := stepConfig
	if rendered, err := util.RenderTemplates(stepConfig, variables); err == nil {
		used = rendered
	}
	tokens, err := w.secretTokensFor(ctx, orgID, refs, used)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(tokens) == 0 {
		return stepConfig, variables, secretref.NewMasker(nil), nil
	}
	if w.secretBackends == nil {
		return nil, nil, nil, fmt.Errorf("this step references secrets but no secret backends are configured on the worker")
	}

	// The organization's own backends are merged in, so that a secret living
	// in one is reported as unreadable here rather than as unconfigured. Every
	// one of them is decentralized, so none of them can supply a value; what
	// changes is which sentence the deploy log gets.
	view, err := w.backendsFor(ctx, org)
	if err != nil {
		return nil, nil, nil, err
	}

	values := make(map[string]string, len(tokens))
	plaintext := make([]string, 0, len(tokens))
	for token, ref := range tokens {
		instance, err := view.Lookup(ref.Backend)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("secret %s (%s scope) lives in backend %q, which is not configured",
				ref.SecretName, ref.Scope, ref.Backend)
		}
		backend, err := instance.Backend()
		if err != nil {
			return nil, nil, nil, fmt.Errorf(
				"secret %s (%s scope) lives in backend %q, which only a satellite can read, but this step runs in Launchbay itself",
				ref.SecretName, ref.Scope, ref.Backend)
		}

		value, err := backend.Read(ctx, orgID, ref.BackendKey)
		if err != nil {
			// The key is not for the deploy log; the name and scope are.
			return nil, nil, nil, fmt.Errorf("failed to read secret %s (%s scope) from backend %q: %w",
				ref.SecretName, ref.Scope, ref.Backend, err)
		}
		values[token] = value
		plaintext = append(plaintext, value)
	}

	return secrets.ReplaceTokens(stepConfig, values), secrets.ReplaceTokens(variables, values), secretref.NewMasker(plaintext), nil
}

// backendsFor is the organization's view of the backends: the installation's,
// filtered to it, plus its own.
func (w *ExecuteStepWorker) backendsFor(ctx context.Context, org *ent.Organization) (*secrets.OrganizationRegistry, error) {
	rows, err := w.orgBackendRepo.ListByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	return w.secretBackends.ForOrganization(org.Name, repository.DeclaredInstances(rows)), nil
}
