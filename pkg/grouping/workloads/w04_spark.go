package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W4: a driver with an elastic executor pool (Spark).
//
// Kubernetes only places pods, and Spark's driver places tasks on executors
// itself, so the scheduler sees a Spark job as its pods: one driver and an
// elastic set of executors (Spark dynamic allocation). The stage DAG, the
// barriers between stages and speculative copies of straggling tasks all stay
// inside Spark (spark.speculation); the scheduler only decides how many
// executors run.
//
// The job is worth d(t) once the driver succeeds. Executors have value through
// finishing sooner: more executors shorten the expected finish time. How much
// sooner comes from the driver's forecasts (Reporter.Forecast), which can see
// the remaining stages and tasks. Losing the driver loses the job, so it is
// protected. Stopping an executor loses its cached and shuffle data, which is
// its restart cost.

// SparkDriver is the job's driver pod. It reports "progress", the fraction of
// tasks done, and should forecast its RemainingWork and its Speedup against
// the executor count.
func SparkDriver(template string) grouping.Leaf {
	return grouping.Leaf{
		Work:  grouping.Pod{Template: template},
		Props: grouping.Props{Protected: true},
	}
}

// SparkExecutor is one executor pod. It reports "throughput", its normalised
// task rate. restart is the work lost with its cached and shuffle data.
// Throughput can fall in a later report, so SparkExecutors' Sum breaks the
// Eval contract.
func SparkExecutor(template string, restart time.Duration) grouping.Leaf {
	return grouping.Leaf{
		Work:  grouping.Pod{Template: template},
		Props: grouping.Props{RestartCost: restart},
	}
}

// SparkExecutors keeps between lo and hi executors. It never ends on its own;
// the job stops it when the driver ends.
func SparkExecutors(executor grouping.Leaf, lo, hi int) grouping.Group {
	return grouping.Group{
		Value: grouping.Sum{Phi: grouping.Metric("throughput"),
			H: grouping.Saturate(float64(hi)), D: grouping.NoUrgency},
		Gen:     grouping.Rep(executor, hi),
		Size:    grouping.Size{Lo: lo, Hi: hi},
		Success: grouping.Never,
	}
}

// SparkJob runs a driver beside its executors. It succeeds or fails with the
// driver; the executors are then stopped, since the root does not re-emit
// them.
func SparkJob(driver grouping.Leaf, executors grouping.Group, d grouping.Urgency) grouping.Group {
	return grouping.Group{
		Value: grouping.ValueFunc(func(rs []grouping.Report, t time.Duration) float64 {
			if grouping.CountSucceeded(rs) >= 1 {
				return d(t)
			}
			return 0
		}),
		Gen:     grouping.List(driver, executors),
		Success: grouping.SucceededAtLeast(1),
		Failure: grouping.FailedAtLeast(1),
	}
}
