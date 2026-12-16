package analysis

import (
	"sync"

	"github.com/mrruke12/ala-transit-scope/internal/routing"
)

const maxCachedTables = 24

type gridKey struct {
	grid   Grid
	tables [maxTargets][scenarioCount]routing.TableKey
	goals  int
}

type cachedTable struct {
	key   routing.TableKey
	table *routing.Table
	bytes int64
}

type cachedGrid struct {
	key          gridKey
	surfaces     []Surface
	settings     aggregation
	aggregate    Surface
	hasAggregate bool
}

// Cache retains a bounded FIFO of complete tables and the last complete grid.
// References returned to callers remain valid after eviction.
type Cache struct {
	mu         sync.Mutex
	budget     int64
	tableBytes int64
	tables     []cachedTable
	grid       cachedGrid
}

func NewCache(bytes int64) *Cache { return &Cache{budget: max(0, bytes)} }

func (c *Cache) getTable(key routing.TableKey) *routing.Table {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, item := range c.tables {
		if item.key == key {
			return item.table
		}
	}
	return nil
}

func (c *Cache) putTables(items []cachedTable) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	limit := c.budget / 4
	for _, item := range items {
		if item.table == nil || item.bytes > limit {
			continue
		}
		exists := false
		for _, current := range c.tables {
			if current.key == item.key {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		for c.tableBytes+item.bytes > limit || len(c.tables) >= maxCachedTables {
			c.tableBytes -= c.tables[0].bytes
			copy(c.tables, c.tables[1:])
			c.tables[len(c.tables)-1] = cachedTable{}
			c.tables = c.tables[:len(c.tables)-1]
		}
		c.tables = append(c.tables, item)
		c.tableBytes += item.bytes
	}
}

func (c *Cache) getGrid(key gridKey) (cachedGrid, bool) {
	if c == nil {
		return cachedGrid{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.grid, c.grid.surfaces != nil && c.grid.key == key
}

func (c *Cache) putGrid(grid cachedGrid) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	limit := c.budget - c.budget/4
	bytes := surfaceBytes(grid.key.grid.Len())
	if bytes*int64(grid.key.goals) > limit {
		return
	}
	if bytes*int64(grid.key.goals+1) > limit {
		grid.aggregate, grid.hasAggregate = Surface{}, false
	}
	c.grid = grid
}
