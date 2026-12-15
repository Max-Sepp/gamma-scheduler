// Package workloads writes the test workloads W1-W10 with the grouping
// library. Each file is one workload and matches one grouping in
// notes/research-exploration/grouping-abstraction.md. Application logic the
// scheduler cannot know (a searcher, an exploit step, a reward model) is
// passed in as a function or Generator.
//
// Conventions for leaf reports used here:
//   - "score": a trial's best score so far, in [0, 1];
//   - "x": the Moments of a Monte Carlo stream's samples so far;
//   - "edges": the set of edges a fuzzer has covered so far;
//   - "complete" and "done": 1 once training has finished;
//   - "throughput": a worker's normalised throughput, in [0, 1];
//   - "progress": the fraction of a leaf's work done, in [0, 1] (a Spark
//     job's tasks, a coded piece, a CI shard's tests);
//   - "steps": the training steps a DDP gang has finished;
//   - "reward": an RL sample's reward;
//   - "round": the last PBT interval a member has finished.
//
// Leaves with known remaining work should also send it in a Forecast
// (RemainingWork, Speedup, PFail). Some metrics, such as "progress" for W3
// and W8 and "steps" for W6, are not read by any value yet: how they enter
// depends on the objective (notes/research-exploration/objective-proposals.md).
package workloads
