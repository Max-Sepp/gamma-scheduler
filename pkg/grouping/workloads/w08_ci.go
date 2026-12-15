package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W8: fail-fast all of n (a CI matrix).
//
// Every shard must pass, each with up to `retries` attempts, and the run fails
// as soon as one shard fails for good. The value of CI is knowing the answer,
// pass or fail, early: the job is worth d(t) once all shards have passed or
// any has failed. Because a failure also gives the answer, the urgency curve
// makes shards that often fail worth running first. Each shard reports
// "progress" and forecasts its RemainingWork and PFail from CI history.

// CI runs every shard with retries and fails fast.
func CI(retries int, d grouping.Urgency, shards ...grouping.Leaf) grouping.Group {
	n := len(shards)
	nodes := make([]grouping.Node, n)
	for i, s := range shards {
		nodes[i] = grouping.Retry(s, retries, d)
	}
	value := grouping.ValueFunc(func(rs []grouping.Report, t time.Duration) float64 {
		for _, r := range rs {
			if r.Status == grouping.Failed {
				return d(t)
			}
		}
		if grouping.CountSucceeded(rs) == n {
			return d(t)
		}
		return 0
	})
	return grouping.Group{
		Value:   value,
		Gen:     grouping.List(nodes...),
		Size:    grouping.Size{Lo: 0, Hi: n},
		Success: grouping.SucceededAtLeast(n),
		Failure: grouping.FailedAtLeast(1),
	}
}
