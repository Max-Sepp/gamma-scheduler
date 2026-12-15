# Area 3: The optimisation objective

## What the prototype assumed

No objective was stated; each benchmark used its own metric. A paper needs one objective
that the policy approximates and that each workload's metric follows from.

## Candidate: value against the price of contention

Every decision to run or stop a member trades benefit to its group against cost to everyone
else:

- **Benefit:** the member's expected marginal contribution to its group's utility, estimated
  from its score ([Area 2](value-reporting.md)).
- **Cost:** the resources it holds $\times$ the current shadow price of those resources. The price
  is near zero when the cluster is idle and high when it is contended.

> **Run a member if and only if its expected marginal value exceeds the shadow price of the
> resources it uses.**

Members whose value depends on each other (gangs, k-of-n) have no meaningful value on
their own; see [Complements](#complements).

This gives the expected behaviour:
- **Idle cluster:** the price is about 0, so run everything.
- **Contended cluster:** the price is high, so run only the most valuable members.
- **A competitor arrives, then leaves:** the price rises, then falls, so the job shrinks,
  then grows back.

## Within a group vs. across groups

Scores are comparable only between siblings. So there are two levels:

- **Across groups:** the cluster sets each group's share using quotas, priorities and
  fairness.
- **Within a group:** scores decide which members use that share.

Letting groups say how much a share is worth to them would be more efficient but gameable.
Themis-style auctions are one answer.

## Open problems in the grouping package

In [grouping.go](../../pkg/grouping/grouping.go) a root is worth `Weight * Eval`, and the
scheduler values choices by calling `Eval` on sampled futures. Summing roots gives a global
welfare objective, $\max \sum_j w_j \, \mathbb{E}[\text{Eval}_j]$, which needs `Eval` to be
comparable and honest across jobs and tenants. The two-level objective above only needs it
within a group. The two lead to different schedulers.

Problems with the package and workloads as they stand:

- **Time is only priced through urgency.** Time-valued jobs (W2 as coded, W3, W4, W6, W8)
  are worth 0 until done, then $d(t)$, so a member's marginal value is $-d'(t)$ times how much
  sooner it finishes. Quality-valued jobs (W1, W5, W7, W9) use `NoUrgency`, so delay costs
  them nothing. On a shared cluster with steady arrivals (W10) HPO then starves.
- **No horizon.** "What is this member worth" is undefined until it says by when. The horizon is an unstated parameter of the objective.
- **Stock or flow.** W9 never ends and its value saturates, so maximising terminal Eval is
  undefined. The notes call its value a rate, the code a level.
- **The exchange rate lives in the workload files.** All Evals lie in $[0, 1]$, so the trade
  between job types is set by each workload's normaliser `H` and urgency `D`, chosen by
  application authors. This is also the gameable surface: normalising weights per tenant does
  not stop a tenant choosing a steep `HalfLife` to inflate $-d'$.
- **Complements.** `Select(k)`, gangs and all-of-n (W3, W4, W6, W8) have members that are
  worth something only together. See [Complements](#complements).
- **Restart costs are outside Eval.** `Props.RestartCost` and `Size.RestartCost` never enter
  a value, so the real objective is $\sum w \cdot \text{Eval}$ minus switching costs,
  converted to value through $d'$.
- **Idle capacity is not free** with `Rep(Unbounded)` (unbounded growth) or on an
  autoscaling cloud.
- **Monte Carlo's Eval is a step at $\epsilon$,** so a narrowing CI is worth nothing until
  it crosses.
- **The Eval contract is broken** by Monte Carlo and W5 prompt groups (both noted), `Min` in
  `Pipeline`, and `Sum` over replaced throughput reports in W4.

## Complements

`BestOf`, `Union` and `Sum` with concave `H` are roughly submodular, so each member has a
meaningful marginal value: what the group loses without it. Complementary members do not.
With exactly k of a `Select(k)` running, each looks indispensable; with k+1, each looks
worthless. Affected code: `atLeastSucceeded` and the shapes built on it
(`Select`, `All`, `FailFast`), `Gang`, and `Min` in `Pipeline`; workloads W3, W4
(`SparkJob`), W5 (prompt groups, quota, trainer), W6 and W8. `Race`, `Dup` and `Retry`
(k = 1) are substitutes and behave well.

This is scheduler policy, not part of the contract. `Eval` is called on sampled futures, so
the scheduler can compute a group's value at any live size n, $V(n)$, without the
application declaring anything new; the contract names no pricing rule, and `Hint`
describes future members by their expected work. Sampling futures for W3, W6 and W8 needs a
model of member progress, which comes from leaf forecasts
([Area 2](value-reporting.md#reporting-distributions)).

Fixes:

1. **Value progress over time, not terminal success.** W3 and W8 pieces progress
   independently, so a member's real effect is on when the group finishes. Value it by how
   much it moves the expected k-th finish (W3) or last finish (W8), discounted by urgency.
   Below k each piece brings the finish forward; above k extra pieces are straggler
   insurance with smooth, falling value from order statistics. Needs `RemainingWork`
   forecasts and an explicit horizon. Leaves gangs (W6, the W5 trainer) as the only true
   complements.
2. **Decide size first, then members.** The scheduler computes $V(n)$ for each feasible size
   and picks one size per group, a multiple-choice knapsack solved greedily or by dynamic
   programming. Members inside a group are then ranked by their own prospects. TetriSched's
   `nCk` without the MILP.
3. **Concave envelope.** Replace $V(n)$ by its least concave majorant, so a flat-then-jump
   stretch becomes one bundle priced at $(V(k) - V(0))/k$ per member, admitted whole or not
   at all. Price-based rules then work unchanged. By Shapley-Folkman the loss is bounded by
   about one non-concave group per resource, however many groups there are.
4. **Shapley values.** Average marginal value over join orders; for symmetric members it
   splits $V(n)$ evenly. Good for attribution (splitting payments or credit), not for
   deciding whether to add a member.
5. **Leases.** Protect an admitted bundle for a minimum lease, a few restart costs, and
   re-price only when it expires. Damps price oscillation as gangs come and go.
6. **Leave-m-out.** Remove the lowest-ranked m members together, for m = 1..n. Not a policy
   of its own: it is how any of the above can compute $V(n)$ cheaply.

Recommended: fix 1 for W3 and W8; fixes 2 and 3 for gangs and any group whose $V(n)$ is
still not concave; fix 5 for stability. How each proposal uses them is under its
**Complements** item in [objective-proposals.md](objective-proposals.md).

## Lessons from TetriSched

From a summary of Tumanov et al. (EuroSys 2016); check the value constants (Sec. 3, Fig. 5)
before citing.

- Each cycle, all pending jobs' STRL expressions are summed and a MILP maximises the total:
  a welfare objective.
- Values encode time only. SLO jobs have constant value until the deadline, with accepted
  reservations worth 1000 and unreserved SLO jobs 25 times the best-effort constant.
  Best-effort jobs decay linearly.
- Summed deadline steps count deadlines met; summed linear decays $c - sT$ are a constant
  minus total completion time. With weights 1000/25/1 the order is nearly lexicographic.
- Plan-ahead adds one `nCk` option per quantised start time in a window; only jobs starting
  now are launched and the plan is re-solved every 4 s.
- The evaluation uses standard metrics (SLO attainment, mean best-effort latency), not the
  utility.

Takeaways: write down the cluster's goal first and pick utility shapes that encode it; give
every job some time pressure (the linear decay is what prevents starvation); make the
horizon explicit; report standard metrics. The difference to defend: TetriSched values
placement, declared once with runtime estimates; gamma-scheduler values progress, updated
during the run, and so asks whether a running member is still worth its resources.

## Smooth objectives

Aim: keep general goals like TetriSched's (deadlines met, quality per resource, fairness)
but make them change gradually so gradient-based and ML methods apply.

- **Smooth the expectation, not the goal.** A deadline step $\mathbf{1}[T \le D]$ has
  expectation $P(T \le D)$, which is smooth in the allocation whenever $T$'s distribution
  shifts smoothly with resources. A sigmoid of width $\tau$ optimises something else; if one
  is used, anneal $\tau \to 0$.
- **Concavity is what matters.** If every job's expected utility is concave in its
  allocation, $\max \sum_i w_i U_i(x_i)$ under capacity is convex, "run iff marginal value >
  shadow price" is the KKT condition, and the price is the dual variable of the capacity
  constraint. This is Kelly's network utility maximisation (NUM); log utilities give
  proportional fairness.
- **Which time values are concave.** With remaining work $W$ and rate $x$, $T = W/x$.
  Linear urgency $1 - T/H$ and $-\log T$ are concave in $x$. `HalfLife`, $e^{-W/(xh)}$, is
  S-shaped. A deadline step's expectation $F_W(xD)$ is concave only where the density of $W$
  is decreasing.
- **Decisions stay discrete.** Pods are integers; gangs, k-of-n and restarts are
  all-or-nothing. Either relax and round (fits NUM), or use a stochastic policy, whose
  expected reward is smooth even with step rewards, with potential-based shaping (Ng et al.
  1999) for sparse credit.

Smooth versions per workload:

- **W1, W7:** expected best score as a function of spend, plus a mild linear time discount.
- **W2:** $\min(1, \epsilon / h)$ or $-\log h$, where the half-width $h \propto 1/\sqrt{n}$.
- **W3:** $\mathbb{E}[d(T_{(k)})]$ with linear or log $d$, $T_{(k)}$ the k-th finish.
- **W4:** $-\mathbb{E}[T]$ or $P(T \le D)$ from the driver's remaining work.
- **W5:** expected informative groups per second (concave, saturating).
- **W6:** $-\mathbb{E}[T]$ with $T = W / \text{thru}(n)$, thru concave.
- **W8:** $P(\text{answer by } D)$ or $-\mathbb{E}[\text{time to answer}]$; fail-likely shards first.
- **W9:** coverage growth, concave, valued as a rate.
- **Deadlines generally:** smooth tardiness $-\tau\,\text{softplus}((T-D)/\tau)$. This
  changes the goal: a little late beats very late.

## Proposals

Six directions are written up in [objective-proposals.md](objective-proposals.md): concave
utilities with shadow prices (A), probabilistic goals (B), a learned policy (C), a market
(D), congestion control (E) and a differentiable fluid model (F). One experiment that
compares them is in [objective-experiment.md](objective-experiment.md).

## Decisions to make

These hold whichever proposal is chosen.

1. **Welfare or two-level.** Decides how far `Eval` must be trusted across jobs.
2. **Horizon or discount.** One explicit window or $\gamma$, set by the scheduler; app
   urgency may only steepen it.
3. **Time pressure for every job.** A default linear decay for quality-valued jobs.
4. **Stock or flow** for open-ended jobs (W9).
5. **Switching costs.** `RestartCost` enters the objective, converted through the group's
   time value, with hysteresis against thrashing.
6. **Cost of idle capacity.** Zero on a fixed cluster, positive with autoscaling.
7. **Contract changes.** The `Eval` contract (monotone in reports, non-increasing in $t$)
   becomes concavity (A), calibration (B) or neither (C).
8. **Evaluation metrics.** Standard ones (deadlines met, time to $\epsilon$, best accuracy
   per core-hour, Jain's index), not only the internal utility.

Report contents and frequency are decided in [Area 2](value-reporting.md).

## Open questions

- **Objective:** maximise total utility under fairness constraints, or minimise wasted work
  under deadlines? W10 points to the first.
- **Shadow price:** computed from pending demand, queue length or utilisation, and how fast
  it should react.
- Do prices converge with a realistic mix of gangs and k-of-n groups (A)?
- Which tier weights give a sensible lexicographic order without starving best-effort work
  (B)?
- Is a simulator faithful enough for a learned policy to transfer to a real cluster (C)?
