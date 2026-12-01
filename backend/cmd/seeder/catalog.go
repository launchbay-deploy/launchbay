package main

import (
	"fmt"
	"launchbay/internal/logic"
	"math/rand"
)

// The shape of the development data.
//
// Everything the seeder writes is described here rather than in the seeding
// code, so that changing what a development environment contains is an edit to
// a table and not to control flow. Names are plausible service names because
// the admin UI is mostly lists of them, and a list of "app-1 … app-16" tells
// you nothing about whether a layout works.

// dimensionGroupSpec is one dimension group and the applications' view of it.
//
// Three groups exist with different numbers of dimensions on purpose: the
// application page renders deploy targets as a grid whose columns are the last
// dimension, so one, two and three dimensions are three different layouts and
// all three need to exist in a development environment.
type dimensionGroupSpec struct {
	name        string
	description string
	config      *logic.DimensionConfig
}

var dimensionGroups = []dimensionGroupSpec{
	{
		name:        "prod-dimensions",
		description: "Environment, region and tenant. The widest group.",
		config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "staging", "prod"},
				"region":      {"us-east", "us-west", "eu-west", "ap-south"},
				"tenant":      {"tenant-a", "tenant-b", "tenant-c"},
			},
			Rules: []logic.DimensionRule{
				{
					When:     map[string][]string{"environment": {"dev"}},
					Then:     map[string][]string{"region": {"us-east"}},
					RuleType: logic.RuleTypeRestrict,
					Priority: 10,
				},
				{
					When:     map[string][]string{"environment": {"prod"}},
					Then:     map[string][]string{"tenant": {"tenant-a", "tenant-b"}},
					RuleType: logic.RuleTypeRestrict,
					Priority: 5,
				},
			},
		},
	},
	{
		name:        "regional",
		description: "Environment and region, for services with no tenant split.",
		config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "staging", "prod"},
				"region":      {"us-east", "eu-west"},
			},
			Rules: []logic.DimensionRule{
				{
					When:     map[string][]string{"environment": {"dev"}},
					Then:     map[string][]string{"region": {"us-east"}},
					RuleType: logic.RuleTypeRestrict,
					Priority: 10,
				},
			},
		},
	},
	{
		name:        "environment-only",
		description: "A single dimension, for services that exist once per environment.",
		config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "staging", "prod"},
			},
		},
	},
}

// applicationSpec is one application and how much history it should have.
type applicationSpec struct {
	name string
	// Which entry in dimensionGroups this application deploys along.
	dimensionGroup string
	// How many versions to create. The design calls for at least five.
	versions int
	// How many deploy targets to have deployed to at least once. Zero means an
	// application that has versions but has never been deployed, which is a
	// state the UI has to render and otherwise would never be seen locally.
	deployedTargets int
	// Whether the most recent deploy to one of its targets failed. Gives the
	// sidebar and the deploy matrix something red to show.
	hasFailure bool
	// Whether releases are preceded by release candidates, so version lists
	// have pre-release tags to show.
	prereleases bool
	// Whether every deployed target stays on the first version. Every later
	// version is then an Available Upgrade, which is what a long upgrades list
	// needs to be seen locally.
	neverUpgraded bool
}

type applicationGroupSpec struct {
	name string
	apps []applicationSpec
}

// Four groups of three to five applications.
//
// web-services/api-gateway stays first and keeps its name because the hacking
// scripts, the satellite walkthrough and the README all refer to it.
var applicationGroups = []applicationGroupSpec{
	{
		name: "web-services",
		apps: []applicationSpec{
			{name: "api-gateway", dimensionGroup: "prod-dimensions", versions: 8, deployedTargets: 7, hasFailure: true},
			{name: "auth-service", dimensionGroup: "prod-dimensions", versions: 6, deployedTargets: 5},
			{name: "web-frontend", dimensionGroup: "regional", versions: 7, deployedTargets: 4},
			{name: "session-store", dimensionGroup: "environment-only", versions: 5, deployedTargets: 3},
		},
	},
	{
		name: "payments",
		apps: []applicationSpec{
			{name: "payment-api", dimensionGroup: "prod-dimensions", versions: 9, deployedTargets: 6, hasFailure: true},
			{name: "ledger", dimensionGroup: "prod-dimensions", versions: 6, deployedTargets: 4},
			{name: "invoice-worker", dimensionGroup: "regional", versions: 5, deployedTargets: 3},
			{name: "fraud-detector", dimensionGroup: "regional", versions: 6, deployedTargets: 2},
			{name: "settlement", dimensionGroup: "environment-only", versions: 5, deployedTargets: 0},
		},
	},
	{
		name: "data-platform",
		apps: []applicationSpec{
			{name: "event-bus", dimensionGroup: "prod-dimensions", versions: 7, deployedTargets: 6},
			{name: "stream-processor", dimensionGroup: "regional", versions: 6, deployedTargets: 4, hasFailure: true},
			{name: "warehouse-sync", dimensionGroup: "environment-only", versions: 5, deployedTargets: 3},
		},
	},
	{
		name: "internal-tools",
		apps: []applicationSpec{
			{name: "admin-portal", dimensionGroup: "regional", versions: 5, deployedTargets: 3},
			{name: "feature-flags", dimensionGroup: "environment-only", versions: 6, deployedTargets: 3},
			{name: "status-page", dimensionGroup: "environment-only", versions: 5, deployedTargets: 2},
			{name: "oncall-bot", dimensionGroup: "environment-only", versions: 5, deployedTargets: 0},
			// Live on 1.0.0 everywhere with twenty releases and release
			// candidates since. Last in the catalog on purpose: everything is
			// drawn from one random source, so appending here leaves every other
			// application's data as it was.
			{name: "ci-runners", dimensionGroup: "regional", versions: 21, deployedTargets: 3, prereleases: true, neverUpgraded: true},
		},
	},
}

// semverSeries returns count ascending semantic versions starting at 1.0.0.
//
// Bumps are weighted towards patch releases so a version list looks like a
// real one: mostly small increments with the occasional minor and major.
func semverSeries(rng *rand.Rand, count int) []string {
	major, minor, patch := 1, 0, 0
	out := make([]string, 0, count)
	out = append(out, "1.0.0")
	for len(out) < count {
		switch n := rng.Intn(10); {
		case n < 6:
			patch++
		case n < 9:
			minor, patch = minor+1, 0
		default:
			major, minor, patch = major+1, 0, 0
		}
		out = append(out, fmt.Sprintf("%d.%d.%d", major, minor, patch))
	}
	return out
}

// semverSeriesWithPrereleases is semverSeries with release candidates.
//
// Minor and major releases are usually preceded by one to three candidates
// (2.1.0-rc.1, 2.1.0-rc.2, then 2.1.0); patch releases never are. The series
// is exactly count long, so it may end on a candidate whose release has not
// been cut yet, which is a state a real version list is often in.
func semverSeriesWithPrereleases(rng *rand.Rand, count int) []string {
	major, minor, patch := 1, 0, 0
	out := make([]string, 0, count)
	out = append(out, "1.0.0")
	for len(out) < count {
		switch n := rng.Intn(10); {
		case n < 5:
			patch++
		case n < 9:
			minor, patch = minor+1, 0
		default:
			major, minor, patch = major+1, 0, 0
		}
		release := fmt.Sprintf("%d.%d.%d", major, minor, patch)
		if patch == 0 && rng.Intn(4) > 0 {
			candidates := 1 + rng.Intn(3)
			for rc := 1; rc <= candidates && len(out) < count; rc++ {
				out = append(out, fmt.Sprintf("%s-rc.%d", release, rc))
			}
		}
		if len(out) < count {
			out = append(out, release)
		}
	}
	return out
}

// stepSequenceFor returns the step sequence definition an application deploys with.
//
// Built from stdlib step types, which need nothing outside the cluster. An
// earlier version used a GitHub Actions step, which the API refused at deploy
// time because its spec fields were named wrongly - so every seeded application
// looked fine and could not actually be deployed, which is most of what a
// development environment is for.
//
// The waits are deliberate. Without them a deploy finishes in about ten
// milliseconds, which is too fast to watch: the live deploy column, its step
// timeline and the matrix's "deploying" cells all describe a state that never
// lasts long enough to see. Spread across the hooks, they make a deploy take
// roughly eight seconds, which is long enough to watch it move and short enough
// not to be a nuisance.
func stepSequenceFor(appName string) map[string]interface{} {
	log := func(name, message string) map[string]interface{} {
		return map[string]interface{}{
			"name": name,
			"type": "stdlib.log",
			"spec": map[string]interface{}{"message": message},
		}
	}
	wait := func(name string, seconds float64) map[string]interface{} {
		return map[string]interface{}{
			"name": name,
			"type": "stdlib.wait",
			"spec": map[string]interface{}{"waitTimeSecs": seconds},
		}
	}

	return map[string]interface{}{
		"type": "StepSequence/v1",
		"name": appName + "-deploy",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"pre": map[string]interface{}{
						"steps": []map[string]interface{}{
							log("Resolve dimensions", "resolving the deploy target for "+appName),
						},
					},
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							log("Fetch secrets", "reading secrets for "+appName),
							wait("Build image", 3),
							wait("Rolling update", 4),
							log("Smoke test", appName+" answered on /healthz"),
						},
					},
					"post": map[string]interface{}{
						"steps": []map[string]interface{}{
							log("Notify Slack", "announced "+appName+" in #deploys"),
						},
					},
					"onFailure": map[string]interface{}{
						"steps": []map[string]interface{}{
							log("Roll back", "rolling "+appName+" back"),
						},
					},
				},
			},
		},
	}
}
