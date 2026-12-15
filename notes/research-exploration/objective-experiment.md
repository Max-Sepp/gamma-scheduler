# One experiment to compare the objective proposals

One shared setup for every proposal in [objective-proposals.md](objective-proposals.md),
with the same jobs, arrivals and reports. Only the scheduling policy changes.

## Setup

- **Cluster:** Kubernetes emulated with KWOK, 64 fake nodes with 8 CPUs each. The real
  gamma controller and scheduler plugins run against it.
- **Leaves:** KWOK pods do no work, so a leaf replayer calls `Progress` and `Finish` on each
  leaf's behalf and completes the pod through KWOK. It replays:
  - W1 trials: learning curves from a tabular HPO benchmark (LCBench);
  - W2 streams: samples from a known distribution;
  - W3 pieces: run times from a recorded straggler distribution;
  - W6 workers: steps at a throughput concave in gang size, with a 90 s restart.
- **Time:** 10 times faster than real time, so a 2-hour run takes 12 minutes. Pod start-up
  is scaled with it.

## Workload mix

One workload per kind of value:

- **W1 HPO (ASHA):** quality; best score per core-hour.
- **W2 Monte Carlo:** precision; time to reach $\epsilon$.
- **W3 CodedMatMul:** quorum, time-valued; deadline met.
- **W6 elastic DDP:** gang, time-valued; deadline met.

Jobs arrive at the times of a scaled Philly trace and belong to three tenants of equal
share. Each run contains one squeeze: a large W1 search fills the cluster, a W2 job arrives
at 40 minutes and leaves at 80.

## Held fixed

- **Reports:** every leaf sends `score`, `Moments`, `progress` and remaining work as
  quantiles in every run. Systems that cannot use them ignore them.
- **Arrivals:** the same trace per seed across systems, so results are paired.

## Varied

- **System:** L1, the control (below); G1 Kueue with preemption and elastic
  workloads; proposals A, B, C (trained beforehand in the
  discrete simulator), E (AIMD and primal rule), F (planning online); U1, F fed oracle
  remaining work and learning curves (upper bound).
- **Load:** 0.6, 0.9 and 1.2 times capacity.

8 systems $\times$ 3 loads $\times$ 10 seeds = 240 runs.

## Control

L1 is the default kube-scheduler with no gamma controller or plugins: every pod a job
creates is placed when there is room and runs to the end, with no pruning, pausing or
resizing. Jobs keep their default sizes (W1 runs its full search, W2 a fixed sample count,
W3 `completions = k`, W6 a fixed gang size). Leaves still send the same reports, which
nothing reads. Every other system is reported as a paired difference from L1 on the same
seed, so L1 also measures how large the problem is at each load.

## Metrics

- Goal per workload (above): does each kind of job get what it wants?
- Jain's index over tenants' shares: is it fair?
- Time to yield and to reclaim in the squeeze: does it react to contention?
- Restarts per hour: is it stable?
- API-server writes per second: is it cheap enough for Kubernetes?

## Hypotheses

- A beats G1 on every goal at loads 0.9 and 1.2, and is fairest.
- B meets the most deadlines (W3, W6).
- C matches or beats A and B at the loads it was trained on, and degrades at 1.2 if not
  trained there.
- E comes within 10% of A's goals with no central optimiser, and yields fastest in the
  squeeze.
- F comes within 5% of U1 and beats A on W3 and W6, where A's concavity does not hold.
- Every system beats L1; nothing beats U1.

## Results to produce

- One table: systems against metrics at load 0.9, as mean $\pm$ 95% CI, with each
  system's paired difference from the L1 control.
- One figure per goal: the goal against load, one line per system.
- One figure for the squeeze: live pods per job over time for A, E, F and G1.

## Limits

- Replayed leaves are not real computation. Repeat the load-0.9 runs for the best two
  systems and G1 on a small real cluster and report the difference.
- C depends on its simulator; report the gap between its simulated and emulated results.
