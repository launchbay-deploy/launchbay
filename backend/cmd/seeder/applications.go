package main

import (
	"context"
	"fmt"
	"launchbay/ent"
	entdeploy "launchbay/ent/deploy"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"math/rand"
	"time"
)

// seedApplication creates one application with its versions and deploy history.
//
// Returns the number of deploys written, for the summary.
func seedApplication(
	ctx context.Context,
	client *ent.Client,
	rng *rand.Rand,
	spec applicationSpec,
	group *ent.ApplicationGroup,
	dimGroup *ent.DimensionGroup,
	dimConfig *logic.DimensionConfig,
	user *ent.User,
) (int, error) {
	app, err := client.Application.Create().
		SetName(spec.name).
		SetApplicationgroupID(group.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(stepSequenceFor(spec.name)).
		// Every seeded version is semver, and the version type is what makes
		// the application order them by semver.
		SetVersionRequirements(map[string]interface{}{"version_type": map[string]interface{}{"type": "semver"}}).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to create application %s: %w", spec.name, err)
	}

	versions, err := seedVersions(ctx, client, rng, app, spec)
	if err != nil {
		return 0, err
	}

	events := planDeploys(rng, spec, dimConfig, len(versions))
	if err := writeDeploys(ctx, client, rng, app, versions, events, user); err != nil {
		return 0, err
	}

	return len(events), nil
}

// seedVersions creates an application's versions, oldest first.
//
// created_at is set explicitly and spread over the past months: the API orders
// versions by it to decide which one is newest, so versions created in the same
// millisecond would leave "highest available version" down to insertion order.
func seedVersions(ctx context.Context, client *ent.Client, rng *rand.Rand, app *ent.Application, spec applicationSpec) ([]*ent.Version, error) {
	count := spec.versions
	var names []string
	if spec.prereleases {
		names = semverSeriesWithPrereleases(rng, count)
	} else {
		names = semverSeries(rng, count)
	}
	versions := make([]*ent.Version, 0, len(names))

	// Oldest version lands roughly four months back, newest a few days ago.
	age := time.Duration(100+rng.Intn(30)) * 24 * time.Hour
	step := (age - 3*24*time.Hour) / time.Duration(count)

	for i, name := range names {
		createdAt := time.Now().Add(-age + time.Duration(i)*step)
		v, err := client.Version.Create().
			SetVersion(name).
			SetApplicationID(app.ID).
			SetCreatedAt(createdAt).
			SetMetadata(map[string]interface{}{
				"git_commit": fmt.Sprintf("%08x", rng.Uint32()),
				"built_by":   "ci/github",
			}).
			Save(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to create version %s for %s: %w", name, app.Name, err)
		}
		versions = append(versions, v)
	}
	return versions, nil
}

// deployEvent is one deploy that will be written, in the order it happened.
type deployEvent struct {
	target     map[string]string
	versionIdx int
	status     string
	byUser     bool
}

// planDeploys works out an application's deploy history.
//
// Every deploy is terminal. Nothing in a seeded database is picked up by a
// worker, so a pending or running row would sit in flight forever and the UI
// would show a deploy that never finishes. Live deploys have to be made by
// actually deploying something.
//
// The history is built per target and then interleaved, so that each target's
// deploys stay in version order while the application as a whole has deploys
// spread across its timeline.
func planDeploys(rng *rand.Rand, spec applicationSpec, dimConfig *logic.DimensionConfig, versionCount int) []deployEvent {
	if spec.deployedTargets == 0 || versionCount == 0 {
		return nil
	}

	combos := logic.NewDimensionValidatorFromConfig(dimConfig).GetAllValidCombinations()
	if len(combos) == 0 {
		return nil
	}

	// A deterministic subset, so that a matrix has both deployed and
	// never-deployed cells rather than being uniformly full.
	order := rng.Perm(len(combos))
	count := spec.deployedTargets
	if count > len(combos) {
		count = len(combos)
	}
	targets := make([]map[string]string, 0, count)
	for _, i := range order[:count] {
		targets = append(targets, combos[i])
	}

	newest := versionCount - 1
	chains := make([][]deployEvent, len(targets))

	for i, target := range targets {
		// Most targets are up to date; the rest are deliberately behind, which
		// is what the deploy matrix marks and what available upgrades lists.
		//
		// The target that is about to get a failed deploy is always behind: the
		// failure is an attempt to move it to the next version, so there has to
		// be a next version for it to fail on.
		failHere := spec.hasFailure && i == 0
		final := newest
		switch {
		case spec.neverUpgraded:
			final = 0
		case failHere || rng.Intn(10) < 4:
			final = newest - 1 - rng.Intn(3)
			if final < 0 {
				final = 0
			}
		}

		// One to three deploys leading up to the version now live there.
		chainLen := 1 + rng.Intn(3)
		if chainLen > final+1 {
			chainLen = final + 1
		}
		idx := make([]int, chainLen)
		idx[chainLen-1] = final
		for j := chainLen - 2; j >= 0; j-- {
			prev := idx[j+1] - 1 - rng.Intn(2)
			if prev < 0 {
				prev = 0
			}
			idx[j] = prev
		}

		chain := make([]deployEvent, 0, chainLen+1)
		for _, versionIdx := range idx {
			status := "success"
			// An occasional abandoned deploy partway through the history.
			if rng.Intn(12) == 0 && versionIdx != final {
				status = "cancelled"
			}
			chain = append(chain, deployEvent{
				target:     target,
				versionIdx: versionIdx,
				status:     status,
				byUser:     rng.Intn(3) > 0,
			})
		}

		// A failed attempt at the next version, after everything else. The
		// target stays on the version that last succeeded, and the newest
		// deploy for it is a failure.
		if failHere && final < newest {
			chain = append(chain, deployEvent{
				target:     target,
				versionIdx: final + 1,
				status:     "failure",
				byUser:     true,
			})
		}

		chains[i] = chain
	}

	// Interleave: round by round across targets.
	longest := 0
	for _, c := range chains {
		if len(c) > longest {
			longest = len(c)
		}
	}
	events := make([]deployEvent, 0)
	for round := 0; round < longest; round++ {
		for _, c := range chains {
			if round < len(c) {
				events = append(events, c[round])
			}
		}
	}
	return events
}

// writeDeploys persists the planned deploys oldest first, updating the
// current-version index exactly as a real successful deploy does.
func writeDeploys(
	ctx context.Context,
	client *ent.Client,
	rng *rand.Rand,
	app *ent.Application,
	versions []*ent.Version,
	events []deployEvent,
	user *ent.User,
) error {
	if len(events) == 0 {
		return nil
	}

	// The application's most recent deploy lands somewhere between minutes and
	// a couple of days ago, so that "last deploy" differs between applications.
	end := time.Now().Add(-time.Duration(5+rng.Intn(3000)) * time.Minute)
	span := time.Duration(20+rng.Intn(40)) * 24 * time.Hour
	step := span / time.Duration(len(events))
	currentVersions := repository.NewApplicationCurrentVersionRepository(client)

	for i, ev := range events {
		started := end.Add(-span + time.Duration(i+1)*step)
		duration := time.Duration(40+rng.Intn(260)) * time.Second

		hookStatus := "success"
		switch ev.status {
		case "failure":
			hookStatus = "failure"
		case "cancelled":
			hookStatus = "skipped"
		}

		create := client.Deploy.Create().
			SetApplication(app).
			SetVersion(versions[ev.versionIdx]).
			SetStatus(entdeploy.Status(ev.status)).
			SetTargets(ev.target).
			SetStarted(started).
			SetFinished(started.Add(duration)).
			SetCurrentHook("execute").
			SetHookStatuses(map[string]string{"execute": hookStatus}).
			SetVariables(toAnyMap(ev.target))

		// Deploys with no user are API key deploys, which the UI shows
		// differently from a person's.
		if ev.byUser && user != nil {
			create = create.SetCreatedBy(user)
		}

		d, err := create.Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to create deploy for %s: %w", app.Name, err)
		}

		// Only a success changes what is live, which is what the deploy service
		// does. Going through the same repository keeps the "one row per
		// application and dimension combination" rule in one place.
		if ev.status != "success" {
			continue
		}
		if _, err := currentVersions.UpsertCurrentVersion(ctx, app.ID, ev.target, versions[ev.versionIdx].ID, d.ID); err != nil {
			return fmt.Errorf("failed to record current version for %s: %w", app.Name, err)
		}
	}
	return nil
}

func toAnyMap(in map[string]string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
