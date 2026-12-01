package logic

import (
	"fmt"
	"maps"
	"time"
)

// Picking a rotating dimension's value for a deploy that leaves it out. See
// "Rotating Dimension" and "Rotation Mode" in the backend glossary.

// LiveSibling is a deploy that has not finished, to a sibling target.
type LiveSibling struct {
	DeployID string
	Status   string
}

// RotationPick is a deploy target after picking.
type RotationPick struct {
	// Target is the deploy target, with the picked value when there was one
	// to pick, and as it was given otherwise.
	Target map[string]string
	// Picked is true when Launchbay chose the rotating dimension's value.
	Picked bool
}

// RotationSiblings returns the valid combinations that are target with a
// value of the rotating dimension, in declared order: what a pick chooses
// among. None when the group has no rotating dimension, target names its
// value, or no value of it would make target valid.
func RotationSiblings(config *DimensionConfig, checker *DeployTargetChecker, target map[string]string) []map[string]string {
	dimension, ok := config.RotatingDimension()
	if !ok {
		return nil
	}
	if _, named := target[dimension]; named {
		return nil
	}
	var siblings []map[string]string
	for _, value := range config.Dimensions[dimension] {
		sibling := maps.Clone(target)
		sibling[dimension] = value
		if checker.Check(sibling).Valid {
			siblings = append(siblings, sibling)
		}
	}
	return siblings
}

// RotationHistory is what a pick is made from, each by CombinationKey of a
// full target.
type RotationHistory struct {
	// LastSucceeded is when each target's current version was last set: when
	// its last successful deploy finished.
	LastSucceeded map[string]time.Time
	// CurrentVersion is the version, by internal ID, each target runs.
	CurrentVersion map[string]int
	// Live are the targets with a deploy that has not finished.
	Live map[string]LiveSibling
}

// PickRotatingValue fills in the rotating dimension's value when target
// leaves it out and some value would make it a valid combination.
//
// The siblings are those valid combinations: target with each value of the
// rotating dimension, in declared order. Nothing is picked while a sibling
// has a deploy that has not finished. Then, by the dimension's rotation mode:
//
//   - cycle takes the value after the sibling whose last deploy succeeded most
//     recently, wrapping around, or the first value when none has succeeded; a
//     value whose deploy failed has no newer success, so it is picked again
//     before the rotation moves on. Of two siblings that succeeded at the same
//     moment, the one declared first counts as the more recent;
//   - fill takes the first sibling not running versionID, and refuses when
//     every one runs it. A value whose deploy of the version failed does not
//     run it, so it is picked again.
//
// A target that names the value, that the dimension does not apply to, or
// that no value would make valid is returned as it is, for the usual checks
// to judge.
func PickRotatingValue(
	config *DimensionConfig,
	checker *DeployTargetChecker,
	target map[string]string,
	history RotationHistory,
	versionID int,
) (RotationPick, error) {
	unchanged := RotationPick{Target: target}
	siblings := RotationSiblings(config, checker, target)
	if len(siblings) == 0 {
		return unchanged, nil
	}
	dimension, _ := config.RotatingDimension()

	for _, sibling := range siblings {
		if deploy, busy := history.Live[CombinationKey(sibling)]; busy {
			return unchanged, fmt.Errorf(
				"cannot pick a value of %q while %s=%s has a deploy that has not finished (deploy %s is %s); wait for it, or name a value of %q to deploy to it directly",
				dimension, dimension, sibling[dimension], deploy.DeployID, deploy.Status, dimension)
		}
	}

	if config.RotationModeOf(dimension) == RotationModeFill {
		for _, sibling := range siblings {
			if current, ok := history.CurrentVersion[CombinationKey(sibling)]; !ok || current != versionID {
				return RotationPick{Target: sibling, Picked: true}, nil
			}
		}
		return unchanged, fmt.Errorf("nothing to do: every value of %q for this target already runs this version; name a value of %q to deploy to it again",
			dimension, dimension)
	}

	next := 0
	var newest time.Time
	for i, sibling := range siblings {
		if succeeded, ok := history.LastSucceeded[CombinationKey(sibling)]; ok && succeeded.After(newest) {
			newest = succeeded
			next = (i + 1) % len(siblings)
		}
	}
	return RotationPick{Target: siblings[next], Picked: true}, nil
}
