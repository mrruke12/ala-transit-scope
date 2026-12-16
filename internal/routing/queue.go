package routing

import "github.com/mrruke12/ala-transit-scope/internal/graph"

type queueItem struct {
	node    graph.NodeID
	seconds float64
}

type priorityQueue []queueItem

func (q priorityQueue) Len() int      { return len(q) }
func (q priorityQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q priorityQueue) Less(i, j int) bool {
	if q[i].seconds == q[j].seconds {
		return q[i].node < q[j].node
	}
	return q[i].seconds < q[j].seconds
}
func (q *priorityQueue) Push(x any) { *q = append(*q, x.(queueItem)) }
func (q *priorityQueue) Pop() any {
	last := len(*q) - 1
	x := (*q)[last]
	*q = (*q)[:last]
	return x
}
