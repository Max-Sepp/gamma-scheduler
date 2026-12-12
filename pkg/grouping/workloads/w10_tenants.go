package workloads

import "github.com/Max-Sepp/gamma-scheduler/pkg/grouping"

// W10: several tenants sharing one cluster.
//
// Each job is a root tagged with its tenant and a weight. Eval is always in
// [0, 1], so it only says how good a job is relative to its own goal; the
// weight says how much the job matters within its tenant. Tenants share the
// cluster by budget: each has a multiplier on its values, so a tenant that
// inflates all its weights gains nothing.

// Job tags a workload with its tenant and weight.
func Job(tenant string, weight float64, n grouping.Node) grouping.Root {
	return grouping.Root{Node: n, Tenant: tenant, Weight: weight}
}
