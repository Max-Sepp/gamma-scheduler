package grouping

// Common values, generators, predicates and group shapes, built only from
// grouping.go.

import (
	"math"
	"sort"
	"time"
)

// Adapters

// ValueFunc adapts a function to Value.
type ValueFunc func(results []Report, t time.Duration) float64

func (f ValueFunc) Eval(results []Report, t time.Duration) float64 { return f(results, t) }

// GeneratorFunc adapts a function to Generator.
type GeneratorFunc func(View) Step

func (f GeneratorFunc) Next(v View) Step { return f(v) }

// Add returns an Emit step that adds nodes.
func Add(nodes ...Node) Step { return Step{Kind: Emit, Add: nodes} }

// WaitStep returns a Wait step.
func WaitStep() Step { return Step{Kind: Wait} }

// FinStep returns a Fin step.
func FinStep() Step { return Step{Kind: Fin} }

// Moments

// Add returns the element-wise sum of m and o.
func (m Moments) Add(o Moments) Moments {
	return Moments{
		N:       m.N + o.N,
		Sum:     m.Sum + o.Sum,
		SumSq:   m.SumSq + o.SumSq,
		SumCube: m.SumCube + o.SumCube,
	}
}

// Skewness returns the adjusted Fisher-Pearson sample skewness
// G1 = g1 * sqrt(n(n-1)) / (n-2), where g1 = m3 / m2^(3/2) and m2, m3 are the
// second and third central moments. It is 0 with fewer than three samples or
// no spread. Positive skew means a long right tail.
func (m Moments) Skewness() float64 {
	if m.N < 3 {
		return 0
	}
	mean := m.Mean()
	m2 := m.SumSq/m.N - mean*mean
	if m2 <= 0 {
		return 0
	}
	m3 := m.SumCube/m.N - 3*mean*m.SumSq/m.N + 2*mean*mean*mean
	g1 := m3 / math.Pow(m2, 1.5)
	return g1 * math.Sqrt(m.N*(m.N-1)) / (m.N - 2)
}

// Mean returns the sample mean, or 0 with no samples.
func (m Moments) Mean() float64 {
	if m.N == 0 {
		return 0
	}
	return m.Sum / m.N
}

// HalfWidth returns the confidence-interval half-width z * s / sqrt(n), or
// +Inf with fewer than two samples.
func (m Moments) HalfWidth(z float64) float64 {
	if m.N < 2 {
		return math.Inf(1)
	}
	mean := m.Mean()
	variance := (m.SumSq - m.N*mean*mean) / (m.N - 1)
	if variance < 0 {
		variance = 0
	}
	return z * math.Sqrt(variance/m.N)
}

// Projections, normalisers and urgency curves

// Projection picks the number a value aggregates from a report.
type Projection func(Report) float64

// Normaliser squashes a raw aggregate into [0, 1]. It must be monotone.
type Normaliser func(float64) float64

// Urgency is how much a result is worth at time t, in [0, 1] and
// non-increasing. It is what makes finishing sooner worth something, and the
// only thing that does: with NoUrgency, delay costs nothing.
//
// With remaining work W at rate x the finish time is W/x. GraceThenLinear is
// concave in x past its grace period; HalfLife is S-shaped and Deadline is a
// step, so neither suits a price-based scheduler that needs concave values
// (notes/research-exploration/objective-proposals.md, proposal A).
type Urgency func(t time.Duration) float64

// SuccessCount is 1 for a succeeded child, else 0.
func SuccessCount(r Report) float64 {
	if r.Status == Succeeded {
		return 1
	}
	return 0
}

// Metric reads a named metric.
func Metric(name string) Projection {
	return func(r Report) float64 { return r.Output.Metrics[name] }
}

// ChildValue reads a child group's Eval.
func ChildValue(r Report) float64 { return r.Output.Value }

// Saturate maps x to x / target, clamped to [0, 1].
func Saturate(target float64) Normaliser {
	return func(x float64) float64 { return Clamp01(x / target) }
}

// Clamp01 clamps x to [0, 1].
func Clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

// BestOf returns the largest value clamped to [0, 1], or 0 if there is none.
func BestOf(top []float64) float64 {
	if len(top) == 0 {
		return 0
	}
	return Clamp01(top[0])
}

// NoUrgency is always 1.
func NoUrgency(time.Duration) float64 { return 1 }

// Deadline is 1 until by, then 0.
func Deadline(by time.Duration) Urgency {
	return func(t time.Duration) float64 {
		if t <= by {
			return 1
		}
		return 0
	}
}

// HalfLife halves every h.
func HalfLife(h time.Duration) Urgency {
	return func(t time.Duration) float64 {
		return math.Exp2(-float64(t) / float64(h))
	}
}

// GraceThenLinear is 1 until grace, then falls linearly to 0 at horizon.
func GraceThenLinear(grace, horizon time.Duration) Urgency {
	return func(t time.Duration) float64 {
		switch {
		case t <= grace:
			return 1
		case t >= horizon:
			return 0
		default:
			return 1 - float64(t-grace)/float64(horizon-grace)
		}
	}
}

// Values

// Sum is H(sum of Phi) * D.
type Sum struct {
	Phi Projection
	H   Normaliser
	D   Urgency
}

func (f Sum) Eval(results []Report, t time.Duration) float64 {
	s := 0.0
	for _, r := range results {
		s += f.Phi(r)
	}
	return f.H(s) * f.D(t)
}

// TopK is H(the K largest Phi, descending) * D. H may get fewer than K
// values.
type TopK struct {
	K   int
	Phi Projection
	H   func(top []float64) float64
	D   Urgency
}

func (f TopK) Eval(results []Report, t time.Duration) float64 {
	vals := make([]float64, len(results))
	for i, r := range results {
		vals[i] = f.Phi(r)
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(vals)))
	if len(vals) > f.K {
		vals = vals[:f.K]
	}
	return f.H(vals) * f.D(t)
}

// Min is H(min of Phi) * D, or 0 with no results. Adding a result can lower
// it, so it is only monotone over a fixed set of children.
type Min struct {
	Phi Projection
	H   Normaliser
	D   Urgency
}

func (f Min) Eval(results []Report, t time.Duration) float64 {
	if len(results) == 0 {
		return 0
	}
	m := math.Inf(1)
	for _, r := range results {
		m = math.Min(m, f.Phi(r))
	}
	return f.H(m) * f.D(t)
}

// Union is H(size of the union of Phi) * D.
type Union struct {
	Phi func(Report) []uint64
	H   Normaliser
	D   Urgency
}

func (f Union) Eval(results []Report, t time.Duration) float64 {
	seen := map[uint64]struct{}{}
	for _, r := range results {
		for _, id := range f.Phi(r) {
			seen[id] = struct{}{}
		}
	}
	return f.H(float64(len(seen))) * f.D(t)
}

// MomentsFold is F(sum of Phi, t).
type MomentsFold struct {
	Phi func(Report) Moments
	F   func(total Moments, t time.Duration) float64
}

func (f MomentsFold) Eval(results []Report, t time.Duration) float64 {
	var total Moments
	for _, r := range results {
		total = total.Add(f.Phi(r))
	}
	return f.F(total, t)
}

// Generators

// List emits a fixed set of children once, then finishes.
func List(nodes ...Node) Generator {
	return GeneratorFunc(func(v View) Step {
		if len(v.Children) == 0 && len(nodes) > 0 {
			return Add(nodes...)
		}
		return FinStep()
	})
}

// Rep emits copies of n so that j are unfinished, or with j == Unbounded so
// that one is always pending. It never finishes.
func Rep(n Node, j int) Generator {
	return GeneratorFunc(func(v View) Step {
		unfinished, pending := 0, 0
		for _, c := range v.Children {
			if !c.Status.Ended() {
				unfinished++
			}
			if c.Status == Pending {
				pending++
			}
		}
		if j == Unbounded {
			if pending == 0 {
				return Add(n)
			}
			return WaitStep()
		}
		if unfinished >= j {
			return WaitStep()
		}
		add := make([]Node, j-unfinished)
		for i := range add {
			add[i] = n
		}
		return Add(add...)
	})
}

// Prefix emits first, then defers to rest.
func Prefix(first []Node, rest Generator) Generator {
	return GeneratorFunc(func(v View) Step {
		if len(v.Children) == 0 && len(first) > 0 {
			return Add(first...)
		}
		return rest.Next(v)
	})
}

// Carry returns the handed-off members as Existing nodes.
func Carry(v View) []Node {
	nodes := make([]Node, len(v.HandedOff))
	for i, id := range v.HandedOff {
		nodes[i] = Existing{ID: id}
	}
	return nodes
}

// Predicates

var (
	Never  Predicate = func(View) bool { return false }
	Always Predicate = func(View) bool { return true }
	Done   Predicate = func(v View) bool { return v.Done() }
)

// SucceededAtLeast holds once k children have succeeded.
func SucceededAtLeast(k int) Predicate {
	return func(v View) bool { return v.Succeeded >= k }
}

// FailedAtLeast holds once k children have failed.
func FailedAtLeast(k int) Predicate {
	return func(v View) bool { return v.Failed >= k }
}

// ValueAtLeast holds once the group's Eval reaches u.
func ValueAtLeast(u float64) Predicate {
	return func(v View) bool { return v.Value >= u }
}

// ElapsedAtLeast holds once d has passed since the group started.
func ElapsedAtLeast(d time.Duration) Predicate {
	return func(v View) bool { return v.Elapsed >= d }
}

// SpendAtLeast holds once b resource-seconds are spent.
func SpendAtLeast(b float64) Predicate {
	return func(v View) bool { return v.Spend >= b }
}

// And holds when all ps hold.
func And(ps ...Predicate) Predicate {
	return func(v View) bool {
		for _, p := range ps {
			if !p(v) {
				return false
			}
		}
		return true
	}
}

// Or holds when any of ps holds.
func Or(ps ...Predicate) Predicate {
	return func(v View) bool {
		for _, p := range ps {
			if p(v) {
				return true
			}
		}
		return false
	}
}

// Shapes

// Select succeeds once k nodes succeed and fails once that is impossible. It
// is worth d(t) after k successes, so members beyond k are worth something
// only through d.
func Select(k int, d Urgency, nodes ...Node) Group {
	n := len(nodes)
	return Group{
		Value:   atLeastSucceeded(k, d),
		Gen:     List(nodes...),
		Size:    Size{Lo: 0, Hi: n},
		Success: SucceededAtLeast(k),
		Failure: FailedAtLeast(n - k + 1),
	}
}

// Race succeeds on the first success.
func Race(d Urgency, nodes ...Node) Group { return Select(1, d, nodes...) }

// All succeeds when every node succeeds.
func All(d Urgency, nodes ...Node) Group { return Select(len(nodes), d, nodes...) }

// FailFast is All, failing on the first failure.
func FailFast(d Urgency, nodes ...Node) Group {
	g := All(d, nodes...)
	g.Failure = FailedAtLeast(1)
	return g
}

// Dup runs up to j copies of an idempotent leaf. It panics otherwise.
func Dup(l Leaf, j int, d Urgency) Group {
	if !l.Props.Idempotent {
		panic("grouping: Dup of a leaf that is not idempotent")
	}
	return Group{
		Value:   atLeastSucceeded(1, d),
		Gen:     Rep(l, j),
		Size:    Size{Lo: 0, Hi: j},
		Success: SucceededAtLeast(1),
		Failure: Never,
	}
}

// Retry runs one copy of n at a time and fails after r failures.
func Retry(n Node, r int, d Urgency) Group {
	return Group{
		Value:   atLeastSucceeded(1, d),
		Gen:     Rep(n, 1),
		Size:    Size{Lo: 0, Hi: 1},
		Success: SucceededAtLeast(1),
		Failure: FailedAtLeast(r),
	}
}

// Best is worth its top k scores.
func Best(k int, gen Generator, score string, h func([]float64) float64, d Urgency,
	success, failure Predicate) Group {
	return Group{
		Value:   TopK{K: k, Phi: Metric(score), H: h, D: d},
		Gen:     gen,
		Size:    Size{Lo: 0, Hi: Unbounded},
		Success: success,
		Failure: failure,
	}
}

// Accumulate is worth the sum of phi over its children.
func Accumulate(gen Generator, phi Projection, h Normaliser, d Urgency,
	success, failure Predicate) Group {
	return Group{
		Value:   Sum{Phi: phi, H: h, D: d},
		Gen:     gen,
		Size:    Size{Lo: 0, Hi: Unbounded},
		Success: success,
		Failure: failure,
	}
}

// Gang runs lo to hi copies of n together; a resize restarts them all.
func Gang(n Node, lo, hi int, restart time.Duration, v Value, success Predicate) Group {
	return Group{
		Value:   v,
		Gen:     Rep(n, hi),
		Size:    Size{Lo: lo, Hi: hi, RestartOnResize: true, RestartCost: restart},
		Success: success,
		Failure: Never,
	}
}

// Seq runs a, then next(a's output). It fails if either fails. Eval cannot
// tell the two results apart, so the caller supplies v.
func Seq(a Node, next func(Output) Node, v Value) Group {
	return Group{
		Value: v,
		Gen: GeneratorFunc(func(view View) Step {
			switch len(view.Children) {
			case 0:
				return Add(a)
			case 1:
				first := view.Children[0]
				if first.Status != Succeeded {
					return WaitStep()
				}
				var out Output
				if first.Latest != nil {
					out = first.Latest.Output
				}
				return Add(next(out))
			default:
				return FinStep()
			}
		}),
		Size:    Size{Lo: 0, Hi: 1},
		Success: Done,
		Failure: FailedAtLeast(1),
	}
}

// Loop emits body(view) each time the previous round ends, until stop holds.
// body can keep handed-off members with Carry.
func Loop(body func(View) Node, stop Predicate, v Value) Group {
	return Group{
		Value: v,
		Gen: GeneratorFunc(func(view View) Step {
			if n := len(view.Children); n > 0 && !view.Children[n-1].Status.Ended() {
				return WaitStep()
			}
			if stop(view) {
				return FinStep()
			}
			return Add(body(view))
		}),
		Size:    Size{Lo: 0, Hi: 1},
		Success: Done,
		Failure: FailedAtLeast(1),
	}
}

// DAG starts each stage once its dependencies have succeeded and fails if
// any stage fails. deps must be acyclic.
func DAG(stages map[string]Node, deps map[string][]string, v Value) Group {
	names := make([]string, 0, len(stages))
	for name := range stages {
		names = append(names, name)
	}
	sort.Strings(names)
	var order []string // stage name of each emitted child, in emission order
	emitted := map[string]bool{}
	return Group{
		Value: v,
		Gen: GeneratorFunc(func(view View) Step {
			ok := map[string]bool{}
			for i, c := range view.Children {
				if i < len(order) && c.Status == Succeeded {
					ok[order[i]] = true
				}
			}
			var add []Node
			for _, name := range names {
				if emitted[name] {
					continue
				}
				ready := true
				for _, dep := range deps[name] {
					if !ok[dep] {
						ready = false
						break
					}
				}
				if ready {
					emitted[name] = true
					order = append(order, name)
					add = append(add, stages[name])
				}
			}
			if len(add) > 0 {
				return Add(add...)
			}
			if len(emitted) == len(names) {
				return FinStep()
			}
			return WaitStep()
		}),
		Size:    Size{Lo: 0, Hi: Unbounded},
		Success: Done,
		Failure: FailedAtLeast(1),
	}
}

// Pipeline runs producer and consumer together; the slower rate sets Eval.
func Pipeline(producer, consumer Node, phi Projection, h Normaliser, d Urgency,
	success Predicate) Group {
	return Group{
		Value:   Min{Phi: phi, H: h, D: d},
		Gen:     List(producer, consumer),
		Size:    Size{Lo: 0, Hi: 2},
		Success: success,
		Failure: FailedAtLeast(1),
	}
}

// Pure succeeds at once, worth x.
func Pure(x float64) Group {
	return Group{
		Value:   ValueFunc(func([]Report, time.Duration) float64 { return x }),
		Gen:     List(),
		Success: Always,
		Failure: Never,
	}
}

// CountSucceeded counts succeeded reports.
func CountSucceeded(results []Report) int {
	n := 0
	for _, r := range results {
		if r.Status == Succeeded {
			n++
		}
	}
	return n
}

func atLeastSucceeded(k int, d Urgency) Value {
	return ValueFunc(func(results []Report, t time.Duration) float64 {
		if CountSucceeded(results) >= k {
			return d(t)
		}
		return 0
	})
}
