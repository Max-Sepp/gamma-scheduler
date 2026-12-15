package workloads

import "github.com/Max-Sepp/gamma-scheduler/pkg/grouping"

// W9: open-ended allocation (fuzzing).
//
// Fuzzers run against several targets and never finish. The job is worth the
// number of distinct edges covered across all fuzzers, so its value comes
// entirely from progress reports. A fuzzer that keeps finding new edges has a
// high marginal value and keeps its resources; one that has plateaued adds
// little and is the first to be stopped. The job never ends on its own.
//
// The value is a coverage level; the notes call it a rate of new edges. With
// no end, maximising the final level is undefined, so the objective must
// value it as a flow or over a horizon. Each report resends the whole edge
// set, which is too large to send often through the API server.

// Edges returns the edges in a report: a fuzzer's own "edges" set, or for a
// group, the edges of all its children.
func Edges(r grouping.Report) []uint64 {
	ids := append([]uint64(nil), r.Output.Sets["edges"]...)
	for _, c := range r.Output.Results {
		ids = append(ids, Edges(c)...)
	}
	return ids
}

// FuzzTarget runs n copies of fuzzer against one target. totalEdges is the
// target's edge count, used to normalise coverage.
func FuzzTarget(fuzzer grouping.Leaf, n int, totalEdges float64) grouping.Group {
	nodes := make([]grouping.Node, n)
	for i := range nodes {
		nodes[i] = fuzzer
	}
	return coverage(totalEdges, nodes...)
}

// Fuzz runs all targets and is worth their combined coverage.
func Fuzz(totalEdges float64, targets ...grouping.Node) grouping.Group {
	return coverage(totalEdges, targets...)
}

func coverage(totalEdges float64, nodes ...grouping.Node) grouping.Group {
	return grouping.Group{
		Value:   grouping.Union{Phi: Edges, H: grouping.Saturate(totalEdges), D: grouping.NoUrgency},
		Gen:     grouping.List(nodes...),
		Size:    grouping.Size{Lo: 0, Hi: grouping.Unbounded},
		Success: grouping.Never,
		Failure: grouping.Never,
	}
}
