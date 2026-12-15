# Area 2: Value reporting

## What the prototype assumed

- Each leaf calls `Score(score, gradient)`.
- The score is opaque and compared only with its siblings.
- The gradient is a local slope meant to separate "behind but climbing" from "plateaued"
  (report section 3.4).

## Observation

In the prototype the gradient is $(\text{score} - \text{prev}) / \Delta t$ (Listing 6): a finite difference of
values the scheduler already receives. The scheduler can compute it itself.

A reported gradient adds information only when it is a **forecast** the scheduler can't
infer from the score history. For example, an HPO trial knows its learning-rate schedule is
about to decay. A Monte Carlo job knows its variance, so it knows how many more samples
reach $\epsilon$.

## What the workloads report

Every leaf can call `Progress` often. What the reports carry, and whether a value reads it:

- **W1 HPO, W7 PBT:** `score`, read by `TopK`/`BestOf` (W7 also `round`).
- **W2 Monte Carlo:** `Moments["x"]`, read only at the $\epsilon$ step.
- **W3 CodedMatMul, W8 CI:** nothing defined; status only.
- **W4 Spark:** driver `progress` and a `Forecast`, executors `throughput`; the job's value
  reads only the driver's status.
- **W5 RL:** trainer `throughput` and `done`; samples' reward, read only through
  `pInformative`.
- **W6 DDP:** `complete`, read at the end; the concave throughput curve is never reported.
- **W9 Fuzzing:** `Sets["edges"]`, read by `Union`.

Consequences:

- **Time-valued jobs are under-reported.** Nothing W3, W6 and W8 report predicts finish or
  failure, so the scheduler's sampled futures are guesses. Each needs a defined metric
  (piece `progress`, shard `progress`, DDP `steps` and `throughput`) and a value or
  finish-time model that reads it.
- **Only W4 forecasts.** W1 needs one for the experiment below.
- **W2 needs no forecast.** Moments give the variance, so the scheduler can compute the
  samples still needed itself.
- **No resource reporting.** `Spend` is measured by the runtime, so every pod costs the same.
- **Report size.** Each report replaces the last, so W9 resends its whole edge set. Frequent
  reports need deltas, or a size plus a sketch, to spare the API server.

## Reporting distributions

$P(T \le D)$ and the other smooth objectives in [Area 3](optimisation-objective.md) need a
spread, not a mean, and it must depend on the allocation: a CDF of finish time at the
current allocation gives no gradient with respect to resources.

- **Report remaining work, not time.** The leaf reports a distribution of remaining work in
  resource-seconds; the scheduler turns it into a finish-time CDF for any allocation. With
  $T = W/x$, $P(T \le D) = F_W(xD)$ and $\partial_x P(T \le D) = D f_W(xD)$, an exact
  gradient. The app knows its work, the cluster knows the rate, and no cluster state flows
  down.
- **Report throughput against size** where speed-up is not linear (DDP, Spark executors).
- **Report P(fail)** where a failure ends the group (W8).

`Forecast` carries these as `RemainingWork`, `Speedup` and `PFail`
([grouping.go](../../pkg/grouping/grouping.go)). Who can supply what:

- **W1, W7:** future score at future spend, by learning-curve extrapolation (hard; the core
  of question 1 below).
- **W2:** remaining samples, derived by the scheduler from Moments.
- **W3:** remaining work per piece, from piece progress.
- **W4:** remaining work and throughput against executors, from the driver.
- **W5:** P(informative) per prompt group and time per sample, from rewards and lengths.
- **W6:** remaining steps and throughput against size, from the trainer.
- **W8:** duration and P(fail) per shard, from CI history.
- **W9:** a coverage growth curve, from fuzzer stats.

**Complements depend on this.** For k-of-n and all-of-n groups (W3, W8) the scheduler can
only value a member by its effect on the finish time
([Area 3](optimisation-objective.md#complements)) if it can predict member progress. That
prediction comes from these forecasts; without them every such group is a step function.

**Composition.** Leaves report their own distributions; the scheduler builds group ones:
order statistics for k-of-n (Poisson-binomial over $F_{W_i}(x_i D)$), products for all-of-n,
max for best-of. Independence fails for stragglers on one node, so add a correlation term
or use sampled scenarios.

**Calibration.** The scheduler sees outcomes, so it scores each reporter (log score, CRPS,
PIT histograms) and shrinks poorly calibrated reports toward its own estimate. This guards
against optimism and gaming, and is itself a metric for question 1.

## Open questions

1. **Is score plus a scheduler-derived slope enough?** Or do applications need to report a
   forecast?
2. **What does a score mean?** Progress, quality, or probability of being in the useful set.
   One declared meaning per group keeps scores comparable.
3. **How often must scores arrive?** This decides whether reports can go through the API
   server or need a sidecar or gRPC path.
4. **Can learning-curve extrapolation give calibrated score distributions for W1 and W7
   cheaply,** or is the scheduler-derived slope as good?
5. **How correlated are stragglers,** and does assuming independence in order statistics
   matter for W3?

## Experiment

Run W1 and W2 with three signals:

1. Score only.
2. Score + slope computed by the scheduler.
3. Score + forecast: for W1, an app-reported forecast from trials that know their LR
   schedule; for W2, the samples still needed, derived by the scheduler from Moments.

Compare each against the oracle (U1), by distance and by calibration. **Hypothesis:**
signal 2 matches the prototype's reported gradient, and only signal 3 closes the gap to the
oracle. For W2 that needs no app-reported forecast; for W1 it does.
