package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W3: a hard quorum (coded matrix multiplication).
//
// The result can be decoded from any k of n coded pieces, for example 6 of 9.
// Pieces beyond k change nothing about the result, but with a decaying
// urgency curve they still have value as insurance against stragglers,
// because they lower the expected finish time. Once k succeed the rest are
// stopped. Each piece reports "progress" and forecasts its RemainingWork, so
// the scheduler can estimate the k-th finish time.

// CodedMatMul succeeds when k of the pieces succeed; its value halves every
// halfLife.
func CodedMatMul(k int, halfLife time.Duration, pieces ...grouping.Node) grouping.Group {
	return grouping.Select(k, grouping.HalfLife(halfLife), pieces...)
}
