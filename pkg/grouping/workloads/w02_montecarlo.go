package workloads

import (
	"time"

	"github.com/Max-Sepp/gamma-scheduler/pkg/grouping"
)

// W2: stop on stability (Monte Carlo).
//
// Streams of samples run until the 95% confidence interval of the mean is
// narrower than eps, or a deadline passes. Streams are interchangeable: the
// generator always keeps one more ready, so the scheduler can grow the job
// when the cluster is idle and shrink it when busy. A stopped stream's
// samples still count, because each stream reports the moments of all its
// samples so far.
//
// The value is d(t) once the interval is narrow enough. Strictly this is not
// monotone: a new batch of samples can widen the interval estimate. Being a
// step, it also gives a narrowing interval no value until it crosses eps; a
// smooth alternative is min(1, eps/h) for half-width h. The Moments already
// give the variance, so the scheduler can compute the samples still needed
// without a forecast.

// MonteCarlo samples from copies of stream until the mean is known to within
// eps, or until deadline.
func MonteCarlo(stream grouping.Leaf, eps float64, deadline time.Duration, d grouping.Urgency) grouping.Group {
	samples := func(r grouping.Report) grouping.Moments { return r.Output.Moments["x"] }
	converged := func(m grouping.Moments) bool { return m.HalfWidth(1.96) <= eps }
	value := grouping.MomentsFold{
		Phi: samples,
		F: func(m grouping.Moments, t time.Duration) float64 {
			if converged(m) {
				return d(t)
			}
			return 0
		},
	}
	return grouping.Group{
		Value: value,
		Gen:   grouping.Rep(stream, grouping.Unbounded),
		Size:  grouping.Size{Lo: 0, Hi: grouping.Unbounded},
		Success: grouping.Or(
			func(v grouping.View) bool {
				var total grouping.Moments
				for _, r := range v.Results {
					total = total.Add(samples(r))
				}
				return converged(total)
			},
			grouping.ElapsedAtLeast(deadline),
		),
		Failure: grouping.Never,
	}
}
