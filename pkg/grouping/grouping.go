// Package grouping describes a job to gamma-scheduler as a tree, and defines
// how its running pods report progress.
//
// Leaves are pods. A Group values its children's reports with Eval, a score
// in [0, 1] that ignores report order, never drops when reports are added and
// never rises with time. A Root's value is Weight * Eval. The scheduler
// values a choice of what to run by calling Eval on sampled future reports;
// how it turns those values into run, stop, pause and resize decisions is its
// own policy and not part of this contract (see
// notes/research-exploration/optimisation-objective.md). Values should
// describe what the application wants, not anticipate a pricing rule.
//
// The application's Generator decides which children exist. The scheduler
// decides which of them run, within Size and each leaf's Props.
//
// A group ends the first time Success or Failure holds, and Failure wins a
// tie. Its pending children are dropped. Its running and paused children are
// passed to the parent, which keeps those it re-emits as Existing; the rest
// are stopped.
//
// The scheduler never makes a group succeed without Success, never runs a
// group outside its Size, never stops a Protected leaf and never discards a
// report.
//
// This file is what the scheduler implements. library.go builds common shapes
// from it, and workloads/ encodes the test workloads.
package grouping

import (
	"context"
	"time"
)

// Statuses and reports

// Status is a child's state in its group. Succeeded, Failed and Stopped are
// final.
type Status int

const (
	Pending Status = iota // emitted, not running
	Live                  // running
	Paused                // checkpointed and resumable
	Succeeded
	Failed
	Stopped // ended early by the scheduler, the application or a cancel
)

// Ended reports whether s is final.
func (s Status) Ended() bool { return s >= Succeeded }

// Output is a node's report. Each report covers everything produced so far
// and replaces the previous one, so a stopped child's work still counts.
type Output struct {
	Metrics map[string]float64  // e.g. a score, a rate, a count
	Moments map[string]Moments  // running sums of samples
	Sets    map[string][]uint64 // e.g. covered edges

	// Value and Results are set by the runtime on a group's report: its Eval
	// and its children's reports.
	Value   float64
	Results []Report

	// Opaque is passed through untouched, e.g. from one Seq step to the next.
	Opaque []byte
}

// Report is a child's latest Output and its Status.
type Report struct {
	Status Status
	Output Output
}

// TODO: consider sufficient statistics for other distributions. Moments fit
// sample means and roughly normal data. Others need different sums:
//   - log-normal (latencies, run times): n, sum of ln x and sum of (ln x)^2
//   - gamma: n, sum of x and sum of ln x
//   - no fixed family (tails, p99): a mergeable quantile sketch such as
//     t-digest or KLL.

// Moments are the count and the sums of x, x^2 and x^3 over a set of samples.
// They give the mean, variance and skew, and merge by addition.
type Moments struct {
	N, Sum, SumSq, SumCube float64
}

// Nodes

// Node is a Leaf, a Group or an Existing member.
type Node interface{ isNode() }

// ChildID identifies a child within its group. It survives a handoff.
type ChildID string

// Leaf is one pod.
type Leaf struct {
	Work  Work
	Props Props
}

// Work is what a leaf runs; for now always a Pod. Frameworks such as Spark
// and Ray place their own tasks, so the scheduler sees those jobs as their
// worker pods.
type Work interface{ isWork() }

// Pod runs a pod from a template.
type Pod struct {
	Template string
}

func (Pod) isWork() {}

// Props say what the scheduler may do to a leaf. On Kubernetes:
//   - start: pods are created with a scheduling gate, removed when the leaf
//     is chosen to run;
//   - stop: delete the pod, with Signal.Grace as its grace period;
//   - pause: send PauseRequested, wait for Checkpointed, delete the pod, and
//     later create a new one with GAMMA_RESUME_FROM set;
//   - duplicate: create another pod with GAMMA_ATTEMPT incremented; the first
//     to Finish wins and the rest are deleted;
//   - protect: never preempt, and add a PodDisruptionBudget.
type Props struct {
	Checkpointable bool // can be paused and resumed
	Idempotent     bool // copies may run; the first result wins
	// Protected leaves are never stopped by the scheduler, only by the
	// application.
	Protected   bool
	RestartCost time.Duration // work lost on a restart
}

// Group combines its children. Value is required: Submit rejects a group
// without one. The other fields default as WithDefaults shows.
type Group struct {
	Value   Value
	Gen     Generator // nil: no children
	Size    Size      // zero: no limit
	Success Predicate // nil: View.Done
	Failure Predicate // nil: never
}

// WithDefaults fills in a nil Gen, Success or Failure. The runtime calls it on
// every group.
func (g Group) WithDefaults() Group {
	if g.Gen == nil {
		g.Gen = noChildren{}
	}
	if g.Success == nil {
		g.Success = func(v View) bool { return v.Done() }
	}
	if g.Failure == nil {
		g.Failure = func(View) bool { return false }
	}
	return g
}

type noChildren struct{}

func (noChildren) Next(View) Step { return Step{Kind: Fin} }

// Existing keeps a member handed off by an ended child group. It can appear
// in Step.Add directly or inside a new group.
type Existing struct {
	ID ChildID
}

func (Leaf) isNode()     {}
func (Group) isNode()    {}
func (Existing) isNode() {}

// Root is a submitted job. Weight scales its Eval against the tenant's other
// jobs.
type Root struct {
	Node   Node
	Tenant string
	Weight float64
}

// Group state

// Child is an emitted child as its group sees it.
type Child struct {
	ID     ChildID
	Node   Node
	Status Status
	Latest *Report // nil until the child reports
}

// View is what a Generator and the predicates see of a group.
type View struct {
	// Children in emission order. A child the scheduler stops after the
	// generator has finished goes back to Pending.
	Children []Child
	// Results holds one latest report per child that has reported, in no
	// particular order.
	Results []Report
	// Value is Eval(Results, Elapsed).
	Value float64

	Succeeded, Failed, Stopped int
	Elapsed                    time.Duration
	Spend                      float64 // resource-seconds

	// HandedOff are members passed up by ended child groups. Any not
	// re-emitted on the next Generator call are stopped.
	HandedOff   []ChildID
	GenFinished bool
}

// Done reports whether the generator has finished and every child has ended.
func (v View) Done() bool {
	if !v.GenFinished {
		return false
	}
	for _, c := range v.Children {
		if !c.Status.Ended() {
			return false
		}
	}
	return true
}

// Contracts

// Value scores a group's reports at time t since it started, in [0, 1]. Eval
// must ignore the order of results, must not drop when a report is added or
// replaced by a later one, and must not rise with t. The scheduler calls it on
// sampled future reports, so it must be cheap and have no side effects.
type Value interface {
	Eval(results []Report, t time.Duration) float64
}

// Generator decides which children to add and retire. The runtime calls Next
// after every event, one call at a time, and stops calling after Fin.
type Generator interface {
	Next(v View) Step
}

// StepKind is the kind of a Step.
type StepKind int

const (
	Emit StepKind = iota // add Step.Add, stop Step.Stop
	Wait                 // nothing yet
	Fin                  // no more children
)

// Step is a Generator's answer. Add holds new children, or Existing for
// handed-off members. Stop holds unfinished children to retire; they are not
// requeued.
type Step struct {
	Kind StepKind
	Add  []Node
	Stop []ChildID
}

// Hinter is optionally implemented by a Generator to describe members it has
// not emitted yet.
type Hinter interface {
	Hint(v View) Hint
}

// Hint describes the members a Generator expects to emit: how many, and the
// work each will need. The scheduler derives what they are worth from Eval
// and sampled futures, so a Hint carries no value of its own.
type Hint struct {
	Count int
	Work  *Dist // resource-seconds per member; nil if unknown
}

// Unbounded as Size.Hi or a Rep count means no limit.
const Unbounded = 0

// Size bounds the live set: zero children, or between Lo and Hi. Lo > 0 makes
// a gang, started as one block. With RestartOnResize, any change to the live
// set restarts every member at RestartCost.
type Size struct {
	Lo, Hi          int
	RestartOnResize bool
	RestartCost     time.Duration
}

// Predicate is an end condition.
type Predicate func(View) bool

// Runtime reporting

// Reporter is given to every running leaf. Groups do not report; the runtime
// builds their reports from their children's.
type Reporter interface {
	// Progress replaces the leaf's report with its output so far.
	Progress(ctx context.Context, out Output) error

	// Forecast is optional. Use it for what the report history cannot show,
	// such as a learning rate about to decay or a known variance.
	Forecast(ctx context.Context, f Forecast) error

	// Checkpointed records a checkpoint the leaf can resume from.
	Checkpointed(ctx context.Context, ref string) error

	// Finish ends the leaf with Succeeded or Failed.
	Finish(ctx context.Context, status Status, out Output) error

	// Signals carries requests from the scheduler. It is closed once the
	// leaf is stopped.
	Signals() <-chan Signal
}

// Forecast is a leaf's expected future output. FinishIn is 0 if unknown.
//
// RemainingWork, Speedup and PFail are optional and let the scheduler turn a
// forecast into a finish-time distribution for any allocation it considers:
// with remaining work W at rate x, P(finish by D) = F_W(x D). They describe
// the leaf's own work, so no cluster state is needed to fill them in.
type Forecast struct {
	Points   []ForecastPoint // in increasing order of After
	FinishIn time.Duration

	RemainingWork *Dist          // resource-seconds; nil if unknown
	Speedup       []SpeedupPoint // in increasing order of Size; nil if linear
	PFail         float64        // probability of failing before finishing
}

// Dist is a distribution given by quantiles at fixed levels.
type Dist struct {
	Levels    []float64 // increasing, in (0, 1), e.g. 0.1, 0.5, 0.9
	Quantiles []float64 // non-decreasing, one per level
}

// SpeedupPoint is a group's throughput at one size, relative to size 1. A
// leaf that reports for its gang or executor pool (DDP, Spark) fills it in.
type SpeedupPoint struct {
	Size       int
	Throughput float64
}

// ForecastPoint is the expected output after a given time from now.
type ForecastPoint struct {
	After    time.Duration
	Expected Output
}

// SignalKind is a request to a running leaf.
type SignalKind int

const (
	// PauseRequested: checkpoint, call Checkpointed, exit.
	PauseRequested SignalKind = iota
	// StopRequested: report final progress, exit.
	StopRequested
)

// Signal is a request and the time the leaf has to act on it.
type Signal struct {
	Kind  SignalKind
	Grace time.Duration
}

// Environment variables set in every leaf's pod.
const (
	EnvJob        = "GAMMA_JOB"
	EnvNodePath   = "GAMMA_NODE_PATH" // child IDs joined by "/"
	EnvAttempt    = "GAMMA_ATTEMPT"
	EnvResumeFrom = "GAMMA_RESUME_FROM"
)

// LeafIdentity identifies a running leaf. Attempt counts restarts and copies
// from 0. ResumeFrom is the last checkpoint ref after a pause, else empty.
type LeafIdentity struct {
	Job        JobID
	Path       NodePath
	Attempt    int
	ResumeFrom string
}

// Connector gives a running leaf its Reporter.
type Connector interface {
	Identity() (LeafIdentity, error) // from the environment
	Connect(ctx context.Context, id LeafIdentity) (Reporter, error)
}

// Submission

// JobID identifies a submitted job.
type JobID string

// NodePath is the child IDs from the root to a node; the root's is empty.
type NodePath []ChildID

// Submitter runs jobs. Values, generators and predicates are Go functions, so
// they run in the submitting process, and the job lasts only as long as that
// process keeps the Submitter open.
type Submitter interface {
	// Submit starts a job. It fails if any group has a nil Value.
	Submit(ctx context.Context, root Root, opts SubmitOptions) (JobID, error)

	// Watch streams the job's events, starting from its current state, and
	// closes after JobEnded or when ctx is done.
	Watch(ctx context.Context, job JobID) (<-chan Event, error)

	Status(ctx context.Context, job JobID) (JobStatus, error)

	// Cancel stops every member, protected ones too.
	Cancel(ctx context.Context, job JobID) error
}

// SubmitOptions are optional. Labels are copied onto every pod.
type SubmitOptions struct {
	Name      string
	Labels    map[string]string
	Namespace string
}

// EventKind is the kind of an Event.
type EventKind int

const (
	ChildAdded    EventKind = iota
	StatusChanged           // Path moved to Status
	Reported
	HandedOff // Path was passed up when its parent ended
	GroupEnded
	JobEnded // always the last event
)

// Event is one change in a job. Report is set for Reported, GroupEnded and
// JobEnded; By is set when Path was stopped or paused.
type Event struct {
	Kind   EventKind
	Path   NodePath
	Status Status
	Report *Report
	By     Actor
	At     time.Time
}

// Actor is who stopped or paused a node.
type Actor int

const (
	ByScheduler Actor = iota
	ByApp
	ByCancel
)

// JobStatus is a job's current state. Status is Live until the job ends;
// Value is the root's Eval.
type JobStatus struct {
	Status                Status
	Value                 float64
	Elapsed               time.Duration
	Spend                 float64 // resource-seconds
	Live, Paused, Pending int     // leaves in each state
}
