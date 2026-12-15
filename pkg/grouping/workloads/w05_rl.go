package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W5: a quota of groups with a worthless-group abort (RL rollouts).
//
// A trainer gang consumes batches of rollouts. Each training step needs
// `quota` informative prompt groups. A prompt group is G samples of one
// prompt, and it is informative only if their rewards are not all equal, so
// a group whose rewards so far make that impossible is worthless and is
// aborted. Steps over-provision prompt groups; when a step's quota is
// filled, its unfinished prompt groups are handed to the rollout loop, which
// carries them into the next step instead of throwing them away (APRIL-style
// parking).
//
// A prompt group's value is the probability that it ends informative. That
// can fall as equal rewards arrive, so it is not monotone; the abort is what
// acts on that fall.

// PromptGroup samples one prompt g times. pInformative estimates, from the
// samples so far, the probability that the rewards will not all be equal. The
// group fails as soon as that probability is 0. Samples report "reward".
func PromptGroup(sample grouping.Leaf, g int, pInformative func([]grouping.Report) float64) grouping.Group {
	nodes := make([]grouping.Node, g)
	for i := range nodes {
		nodes[i] = sample
	}
	return grouping.Group{
		Value: grouping.ValueFunc(func(rs []grouping.Report, _ time.Duration) float64 {
			return pInformative(rs)
		}),
		Gen:     grouping.List(nodes...),
		Size:    grouping.Size{Lo: 0, Hi: g},
		Success: grouping.Done,
		Failure: func(v grouping.View) bool { return len(v.Results) > 0 && v.Value == 0 },
	}
}

// RolloutStep builds one step of the rollout loop: keep up to `parallel`
// prompt groups going until `quota` of them have ended informative. It first
// re-emits the prompt groups the previous step handed off.
func RolloutStep(prompt grouping.Node, quota, parallel int) func(grouping.View) grouping.Node {
	informative := func(rs []grouping.Report) int {
		n := 0
		for _, r := range rs {
			if r.Status == grouping.Succeeded && r.Output.Value >= 1 {
				n++
			}
		}
		return n
	}
	return func(loop grouping.View) grouping.Node {
		return grouping.Group{
			Value: grouping.ValueFunc(func(rs []grouping.Report, _ time.Duration) float64 {
				return grouping.Clamp01(float64(informative(rs)) / float64(quota))
			}),
			Gen:     grouping.Prefix(grouping.Carry(loop), grouping.Rep(prompt, parallel)),
			Size:    grouping.Size{Lo: 0, Hi: grouping.Unbounded},
			Success: func(v grouping.View) bool { return informative(v.Results) >= quota },
			Failure: grouping.Never,
		}
	}
}

// RL runs a trainer gang of lo to hi workers beside a loop of `steps` rollout
// steps. The slower of the two sets the value. The trainer reports "done"
// when training has finished.
func RL(trainer grouping.Leaf, lo, hi int, restart time.Duration,
	prompt grouping.Node, quota, parallel, steps int) grouping.Group {
	trainerGang := grouping.Gang(trainer, lo, hi, restart,
		grouping.Sum{Phi: grouping.Metric("throughput"), H: grouping.Clamp01, D: grouping.NoUrgency},
		metricReached("done"))
	rollouts := grouping.Loop(RolloutStep(prompt, quota, parallel),
		func(v grouping.View) bool { return len(v.Children) >= steps },
		grouping.Sum{Phi: grouping.ChildValue, H: grouping.Saturate(float64(steps)), D: grouping.NoUrgency})
	return grouping.Pipeline(trainerGang, rollouts, grouping.ChildValue, grouping.Clamp01,
		grouping.NoUrgency, grouping.Done)
}

// metricReached holds once any child has reported the named metric as 1 or
// more.
func metricReached(name string) grouping.Predicate {
	return func(v grouping.View) bool { return anyMetricReached(v.Results, name) }
}

func anyMetricReached(rs []grouping.Report, name string) bool {
	for _, r := range rs {
		if r.Output.Metrics[name] >= 1 {
			return true
		}
	}
	return false
}
