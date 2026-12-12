package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W1: a value-ranked race that grows (hyperparameter search).
//
// The job is worth its best trial's score. It succeeds when the score reaches
// a goal or the budget runs out, and fails after more than 20 trials crash.
// The searcher is application code: it decides when to start a new trial and
// which trials to promote to the next rung. A promotion emits a new trial
// leaf whose pod template resumes from the promoted trial's checkpoint.

// ASHATrial is one checkpointable training trial; a restart loses 20 s.
func ASHATrial(template string) grouping.Leaf {
	return grouping.Leaf{
		Work:  grouping.Pod{Template: template},
		Props: grouping.Props{Checkpointable: true, RestartCost: 20 * time.Second},
	}
}

// ASHA runs up to 16 trials at once from an application searcher.
func ASHA(searcher grouping.Generator, goal, budget float64) grouping.Group {
	return grouping.Group{
		Value:   grouping.TopK{K: 1, Phi: grouping.Metric("score"), H: grouping.BestOf, D: grouping.NoUrgency},
		Gen:     searcher,
		Size:    grouping.Size{Lo: 0, Hi: 16},
		Success: grouping.Or(grouping.ValueAtLeast(goal), grouping.SpendAtLeast(budget)),
		Failure: grouping.FailedAtLeast(21),
	}
}

// HyperbandRung keeps the best k of a fixed set of trial segments, behind a
// barrier: it ends when all of them have ended.
func HyperbandRung(k int, segments ...grouping.Node) grouping.Group {
	return grouping.Best(k, grouping.List(segments...), "score", grouping.BestOf,
		grouping.NoUrgency, grouping.Done, grouping.Never)
}

// HyperbandBracket runs rungs one after another. rung builds the next rung
// from the bracket's view, which holds the previous rung's report.
func HyperbandBracket(rungs int, rung func(grouping.View) grouping.Node) grouping.Group {
	return grouping.Loop(rung,
		func(v grouping.View) bool { return len(v.Children) >= rungs },
		bestChild())
}

// Hyperband runs its brackets side by side and is worth the best of them.
func Hyperband(brackets ...grouping.Node) grouping.Group {
	return grouping.Group{
		Value:   bestChild(),
		Gen:     grouping.List(brackets...),
		Size:    grouping.Size{Lo: 0, Hi: grouping.Unbounded},
		Success: grouping.Done,
		Failure: grouping.Never,
	}
}

// bestChild values a group by its best child group's Eval.
func bestChild() grouping.Value {
	return grouping.TopK{K: 1, Phi: grouping.ChildValue, H: grouping.BestOf, D: grouping.NoUrgency}
}
