package workloads

import "github.com/Max-Sepp/gamma-scheduler/pkg/grouping"

// W7: a fixed population with replace and pause (population-based training).
//
// A population of checkpointable trials trains in intervals. After each
// interval the exploit step keeps the better members, stops the worst and
// starts clones of the best from their checkpoints, keeping the population
// size fixed. The job runs until its budget is spent and is worth its best
// member's score.
//
// Sync PBT uses the end-of-group rule: an interval ends once every member has
// reported its score for that interval, and its still-running members are
// handed to the loop. The exploit step re-emits the members it keeps (they
// carry on without restarting) and leaves out the ones it drops (they are
// stopped). Async PBT has no intervals: its generator retires the worst member
// and adds a clone of the best whenever a score arrives.

// PBTInterval runs the given members until each has reported a "round" of at
// least round.
func PBTInterval(round int, members ...grouping.Node) grouping.Group {
	return grouping.Group{
		Value: grouping.TopK{K: 1, Phi: grouping.Metric("score"), H: grouping.BestOf, D: grouping.NoUrgency},
		Gen:   grouping.List(members...),
		Size:  grouping.Size{Lo: 0, Hi: grouping.Unbounded},
		Success: func(v grouping.View) bool {
			if !v.GenFinished {
				return false
			}
			for _, c := range v.Children {
				if c.Latest == nil || c.Latest.Output.Metrics["round"] < float64(round) {
					return false
				}
			}
			return true
		},
		Failure: grouping.Never,
	}
}

// PBTSync loops over intervals until budget is spent. exploit is application
// code: given the loop's view (the previous interval's report and its
// handed-off members), it returns the next interval's members, using
// grouping.Existing for those it keeps.
func PBTSync(exploit func(loop grouping.View) []grouping.Node, budget float64) grouping.Group {
	body := func(v grouping.View) grouping.Node {
		return PBTInterval(len(v.Children)+1, exploit(v)...)
	}
	return grouping.Loop(body, grouping.SpendAtLeast(budget), bestChild())
}

// PBTAsync runs one population until budget is spent. exploit is application
// code that, each time a member reports a score, returns a Step adding a
// clone of the best member and stopping the worst.
func PBTAsync(exploit grouping.Generator, budget float64) grouping.Group {
	return grouping.Group{
		Value:   grouping.TopK{K: 1, Phi: grouping.Metric("score"), H: grouping.BestOf, D: grouping.NoUrgency},
		Gen:     exploit,
		Size:    grouping.Size{Lo: 0, Hi: grouping.Unbounded},
		Success: grouping.SpendAtLeast(budget),
		Failure: grouping.Never,
	}
}
