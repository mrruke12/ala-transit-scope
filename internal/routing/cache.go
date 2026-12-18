package routing

import (
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
)

// TableKey identifies the shortest-path inputs of one waiting scenario.
type TableKey struct {
	simplified                                                          bool
	network                                                             *graph.Graph
	target                                                              geo.GeoPoint
	scenario                                                            graph.Scenario
	walk, factor, bus, trolleybus, metro, access, limit, wait, transfer float64
}

func (e *Engine) TableKey(target geo.GeoPoint, scenario graph.Scenario) TableKey {
	c := e.config
	if e.graph.HasWalkingNetwork() {
		c.WalkingFactor = 0
	}
	wait := c.MinWaitSeconds
	if scenario == graph.Pessimistic {
		wait = c.MaxWaitSeconds
	}
	return TableKey{
		simplified: c.SimplifiedWalking,
		network:    e.graph, target: target, scenario: scenario,
		walk: c.WalkMPS, factor: c.WalkingFactor, bus: c.BusMPS,
		trolleybus: c.TrolleybusMPS, metro: c.MetroMPS,
		transfer: c.TransferRadiusMeters, access: c.AccessRadiusMeters, limit: c.MaxTripSeconds, wait: wait,
	}
}

// ReuseTable shares immutable entries with a compatible engine so that its
// candidates accept the current engine's origin connections.
func (e *Engine) ReuseTable(table *Table) (*Table, bool) {
	if table == nil || e.TableKey(table.target, table.scenario) != table.engine.TableKey(table.target, table.scenario) {
		return nil, false
	}
	if table.engine == e {
		return table, true
	}
	reused := *table
	reused.engine = e
	return &reused, true
}

// EstimatedBytes includes the table's entries and the router's edge weights.
// Multiple cached tables can share one weights allocation.
func (t *Table) EstimatedBytes() int64 {
	return 40*int64(cap(t.labels)) + 4*int64(len(t.heads)) + 16*int64(len(t.entries)) + 8*int64(t.engine.graph.EdgeCount())
}
