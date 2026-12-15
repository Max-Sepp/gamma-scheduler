# Objective proposals

Six ways to turn [Area 3](optimisation-objective.md) into a scheduler. All assume leaves can
report distributions of remaining work ([Area 2](value-reporting.md#reporting-distributions)).
Novelty of E and F is a judgement, not the result of a literature search; prior work to
check is listed under each.

A plausible combination: **B's objective and reporting inside A's two-level structure.**
Fixed or log-fair shares across tenants, expected goals met within a tenant, remaining-work
distributions from leaves, non-concave groups handled by best response over sizes. E is the
distributed form of A; F can plan centrally with E as the fallback.

## A: concave utilities and shadow prices (NUM)

$$\max_{x} \sum_{\tau \in \text{tenants}} s_\tau \log\Big(\sum_{j \in \tau} w_j\, U_j(x_j)\Big)
\quad \text{s.t.} \quad \sum_j x_j \le C$$

- $x_j$ is the resource rate of group $j$; $U_j$ its expected utility over the horizon,
  required concave and non-decreasing; $s_\tau$ the tenant share. The outer log gives
  proportional fairness; a simpler variant uses fixed shares instead.
- **Utilities:** the concave forms from [Area 3](optimisation-objective.md#smooth-objectives).
  `HalfLife` and `Deadline` are replaced by linear urgency or their concave envelope.
- **Reports:** remaining work as quantiles and, where speed-up is not linear, throughput
  against size. The scheduler fits $U_j$ and $U_j'$ from them.
- **Decision rule (dual decomposition):** hold a price $p$ per resource; each group grows
  while $w_j U_j'(x) > p$; update $p \leftarrow [p + \eta(\sum_j x_j^* - C)]^+$; members
  within a group are ranked by their contribution to $U_j$; round to pods and change only
  if the gain exceeds `RestartCost` converted to value.
- **Complements:** price each group on the concave envelope of $U_j(n)$ (fix 3 in
  [Area 3](optimisation-objective.md#complements)), so dual ascent works unchanged. Value
  W3 and W8 by finish time (fix 1) so fewer groups need the envelope. Best response stays
  easy (evaluate $w_j U_j(n) - p n$ at each feasible $n$), but prices may oscillate: protect
  admitted bundles with a lease (fix 5).
- **Gaming:** inside a tenant it only hurts that tenant; across tenants the log bounds it.
- **Fit:** replace `Eval` with a `Utility` giving value and slope at an allocation.
- **Best for** research question 2. **Risks:** forced concavity distorts deadlines and
  k-of-n; price oscillation; learning-curve utilities for W1 and W7 are weakly grounded.

## B: probabilistic goals, smoothed by expectation

$$\max_x \; \sum_j w_j \, P_x(\text{goal}_j \text{ met by } D_j) \;+\; \lambda \sum_j w_j\,
\frac{\mathbb{E}_x[\Delta Q_j]}{\text{core-hours}_j} \;-\; \text{switching costs}$$

- The first term counts expected goals met (deadline, $\epsilon$, quorum, CI answer); the
  second values quality-valued jobs by expected gain per resource. Tiered weights (1000/25/1)
  give a near-lexicographic order.
- **Goal probabilities:** single finish (W4, W6) $F_W(xD)$; k of n (W3) a Poisson-binomial
  tail over $F_{W_i}(x_i D)$; all of n (W8) $\prod_i F_{W_i}(x_i D)$ plus P(any fail);
  precision (W2) $P(n(x, D) \ge n_\epsilon)$ from Moments; quota (W5) P(quota by the step
  deadline).
- **Decision rule:** each cycle draw $S$ scenarios from the reported distributions (with
  correlation for co-located members); gradient ascent on a fractional allocation, with
  gradients from $F_W(xD)$, an annealed smoothed indicator or a likelihood-ratio estimator;
  round, keep `Protected` members, apply hysteresis; re-solve every cycle over a fixed
  horizon and launch only what starts now.
- **Complements:** already fix 1. The Poisson-binomial goal probability is smooth in each
  member's allocation, so its gradient gives every W3 and W8 member a marginal value with no
  cliff. Gangs remain: in the rounding step evaluate the goal probability at each feasible
  gang size (fix 2).
- **Fairness:** external, by fixed shares or a constraint. Calibration scoring limits
  optimistic reports.
- **Fit:** add a goal per group and distribution forecasts.
- **Best for** research questions 1 and 3. **Risks:** non-convex, so local optima; silent
  degradation with poorly calibrated distributions; scenario cost per cycle.

## C: learned policy with potential-based shaping

$$\max_\pi \; \mathbb{E}_\pi\Big[\sum_t \gamma^t r_t\Big], \qquad
r_t = \sum_j w_j \,\mathbf{1}[\text{goal}_j \text{ met at } t] + \text{quality gains} -
\text{switching costs}$$

- $\gamma$ is the explicit horizon and the time pressure that prevents starvation.
- **Shaping:** add $\gamma\,\Phi(s') - \Phi(s)$ with $\Phi(s) = \sum_j w_j \hat{V}_j(s)$, the
  expected value from reports. This keeps the optimal policy and makes sparse rewards dense.
- **Reports** are state features; better reports help learning but are not needed for
  correctness.
- **Policy:** per group grow, shrink, pause, duplicate or keep; per member stop or start,
  with attention over members for variable sizes. Trained with PPO in a trace-driven
  simulator of W1-W9; `Protected` and `Size` enforced by action masking; a fallback
  heuristic (A's best response) when out of distribution.
- **Complements:** shape the action space as fix 2: the policy picks a size per group,
  then a masked choice of members, so gangs and k-of-n are a choice among a few sizes, not
  per-member credit assignment. Expected finish time (fix 1) makes a good potential $\Phi$;
  Shapley values (fix 4) can split credit between members.
- **Fairness** in the reward or as a constraint. Gaming is hard to reason about: the
  policy may learn to trust a misreporting feature.
- **Best for** research question 1; question 3 becomes a feature ablation. **Risks:**
  simulator fidelity, interpretability, training cost, a weaker fairness story.

## D: a market between tenants

A replacement for C if an ML policy is out of scope. Each tenant gets credits per unit time
in proportion to its share; groups bid their marginal utility (from A or B) in a
second-price or Themis-style auction. Truthful under the right mechanism, and auction
prices can replace A's dual prices. Risk: complementary bids (k-of-n, gangs) need
combinatorial auctions.

**Complements:** XOR bids, one per feasible size, winning at most one (fix 2), are the
simplest combinatorial bid. If those are too complex, bid one per-member price from the
concave envelope for the whole bundle (fix 3). Bundles are rented for a term (fix 5), and
Shapley values (fix 4) split a shared bundle's payment between tenants.

## E: congestion control for compute

Treat each group like a TCP flow. The cluster publishes one congestion signal per resource
class; each group's controller grows its live set slowly while unmarked, shrinks quickly
when marked, and chooses which members to drop from its own values. No central optimiser.

- **Fit with the requirements.** The controller runs in the gamma runtime (the `Submitter`
  process already runs each job's value functions), not in app code. One quantised number
  per resource class flows down; this bends "no cluster state to tenants", on the argument
  that a coarse price leaks far less than queue depths. One value per resource per
  interval, in a CRD status, is cheap on the API server. Yield and reclaim (the W10
  squeeze) follow from the mark rate.
- **Signal** (RED/ECN style):
  $m_r = \text{clip}\big(\alpha (\text{pending}_r + \text{requested}_r - C_r)/C_r\big) \in [0, 1]$,
  or a price $p_r \leftarrow [p_r + \eta(\text{demand}_r - C_r)]^+$.
- **Controllers.** Weighted AIMD: unmarked $n \leftarrow n + a w$, marked
  $n \leftarrow \lfloor b n \rfloor$, converging to shares in proportion to $w$. With a
  utility, Kelly's primal rule $dn/dt = \kappa(w U'(n) - p)$ converges to A's optimum, so E
  is A in distributed, primal form and AIMD the case with no utility at all.
- **Size.** Each controller evaluates $w V(n) - p n$ over its feasible sizes and moves
  toward the best (fix 2 in [Area 3](optimisation-objective.md#complements), applied
  locally). For groups with concave $V(n)$ (W1, W2, W7, W9, W4 executors) this reduces to
  AIMD or the primal rule; for gangs and k-of-n it moves between whole bundles.
- **Which members.** Shrink by stopping (or pausing, if `Checkpointable`) the members that
  least affect the group's value over the horizon, judged by finish time for W3 and W8
  (fix 1); grow by starting the most valuable pending ones. Values stay inside the group.
  `Protected` leaves are never shrunk.
- **Stability.** Resize only if the gain over the horizon exceeds `RestartCost`; protect
  an admitted bundle for a lease (fix 5); the control interval must be several times pod
  start-up; jitter update times to avoid synchronised shrinking.
- **Enforcement.** A group whose share exceeds what compliant AIMD would give is policed:
  the cluster preempts its lowest-value members.
- **Evaluation:** W10 time to yield and reclaim, Jain's index and convergence time,
  oscillation and restarts per hour, API-server writes against Kueue preemption; baselines
  G1, G2 and A with a central optimiser.
- **Risks:** convergence slower than jobs are long; gangs and k-of-n make control
  non-smooth; a price may still be judged a leak.
- **Prior work to check:** Kelly, Maulloo and Tan (1998); RED and ECN; Pollux's
  co-adaptation; congestion-driven autoscalers in serverless and microservices; Shockwave.

## F: a differentiable fluid model of grouping trees

A continuous-rate simulator of the grouping semantics with every step replaced by a smooth
version, so a schedule's outcome is differentiable in the allocation. Use it to plan online
(differentiable MPC: optimise over a horizon, execute the first step) or to train a policy
offline, then fine-tune with RL on the discrete simulator (C). It replaces TetriSched's MILP
with gradient-based planning over the same kind of horizon.

- **Fluid leaves.** Leaf $i$ has rate $x_i(t)$ and cumulative work
  $c_i(t) = \int_0^t x_i(s)\,ds$. With a reported remaining-work distribution, it has
  finished by $t$ with probability $p_i(t) = F_{W_i}(c_i(t))$, already smooth. Quality
  leaves use a curve $q_i(c_i)$; Monte Carlo $h(n) \propto 1/\sqrt{n}$; fuzzing a concave
  coverage curve.
- **Soft group semantics,** each with a temperature $\tau$ annealed towards 0:
  - k of n (W3), quota (W5): Poisson-binomial tail over $p_i(t)$, by a differentiable
    dynamic programme;
  - all of n (W8, W4 stages): $\prod_i p_i(t)$; fail-fast answer $1 - \prod_i (1 - q^{\text{fail}}_i(t))$;
  - best-of (W1, W7): $\tau \log \sum_i e^{q_i/\tau}$;
  - sum and union (W2, W9): sums of concave curves, union with an overlap discount;
  - gang (W6): gate $\sigma((x - \text{Lo})/\tau)$ times $\text{thru}(x)$;
  - sequence, loop, DAG: a stage's rate gated by its predecessors' completion probability;
  - restart cost: penalty $\lambda \int |\dot{x}|\,dt$, smoothed.
- **Complements:** the k-of-n and all-of-n operators are fix 1 in fluid form, and the
  annealed gang gate is a smoothed concave envelope (fix 3). The weak point is rounding the
  fluid plan to pods: round each group to its best feasible size (fix 2), not member by
  member.
- **Objective,** a flow over horizon $H$, so open-ended jobs are well defined and $D_j$
  need not be concave:

  $$J(x) = \sum_j w_j \int_0^H D_j(t)\, \frac{d}{dt}\mathbb{E}[\text{value}_j(t)]\,dt
  - \lambda \sum_j \int_0^H |\dot{x}_j|\,dt \quad \text{s.t.} \quad \sum_j x_j(t) \le C$$

- **Online:** each cycle build the model from leaf reports; parametrise $x_j(t)$ in a few
  time buckets with capacity enforced by a softmax over groups; a few hundred gradient
  steps warm-started from the last plan; round the first bucket and apply `Size`,
  `Protected` and hysteresis. Solve time is predictable and the model is composed from the
  tree, not compiled into constraints.
- **Offline:** a network over the tree (one embedding per node, built bottom-up, as in
  Decima) trained by backpropagating $J$ through simulated trajectories with Philly
  arrivals, then fine-tuned with RL.
- **Fit:** each value type gains a fluid form (operator name and parameters); the optimiser
  runs as a separate service (JAX or PyTorch).
- **Evaluation:** against an offline MILP and A's prices on the same instances; solve time
  against groups and horizon; the fluid-to-discrete gap for small groups and gangs; whether
  fluid pretraining speeds up RL against Decima-style training from scratch.
- **Risks:** a quorum of 6 is not a fluid; gradients vanish or explode over long horizons;
  annealing can stop in a poor local optimum; two runtimes (Go and Python).
- **Prior work to check:** fluid queueing models; differentiable MPC (Amos et al. 2018);
  differentiable discrete-event simulation; differentiable sorting and top-k; Decima;
  TetriSched and 3Sigma.

## Comparison

- **Smoothness from:** A concavity; B expectation over reported distributions; C a
  stochastic policy and shaping; D prices; E gradual control laws; F soft operators.
- **Optimiser:** A dual ascent, optimal if concave; B gradient over scenarios, local; C PPO
  in a simulator; D an auction; E none central; F gradient-based MPC.
- **Complements** (fixes from [Area 3](optimisation-objective.md#complements)): A the
  concave envelope plus leases; B finish-time probabilities, sizes for gangs; C size-first
  actions; D XOR bids by size; E local size choice plus leases; F fluid operators, rounded
  by size. With A plus B, W3 and W8 go through B's probabilities and gangs through A's
  envelope, with no MILP and no auction.
- **Fairness:** built in for A (log), D (budgets) and E (weighted AIMD); external for B; in
  the reward for C and F.
- **Gaming:** bounded by the log (A), calibration checks (B), weak (C), truthful mechanism
  (D), policing (E).
- **Main risk:** forced concavity (A), calibration (B), simulator (C), mechanism complexity
  (D), convergence speed (E), the fluid-to-discrete gap (F).
