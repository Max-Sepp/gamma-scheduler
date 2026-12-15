package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W6: an elastic gang (distributed data-parallel training).
//
// Between 2 and 8 workers train together. Either the gang runs at a size in
// that range or not at all, and every resize restarts training from the last
// checkpoint, losing about 90 s. The job is worth d(t) when training
// completes, so more workers have value through finishing sooner, and the
// restart cost stops the scheduler resizing for small gains.

// DDP trains with 2 to 8 copies of worker. Workers report "steps" and
// "throughput" as training runs, and "complete" when it has finished. One
// worker forecasts the remaining steps as RemainingWork and the gang's
// Speedup against its size, which the notes expect to be concave.
func DDP(worker grouping.Leaf, d grouping.Urgency) grouping.Group {
	value := grouping.ValueFunc(func(rs []grouping.Report, t time.Duration) float64 {
		if anyMetricReached(rs, "complete") {
			return d(t)
		}
		return 0
	})
	return grouping.Gang(worker, 2, 8, 90*time.Second, value, metricReached("complete"))
}
