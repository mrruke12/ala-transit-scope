package graph

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"

	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/dataset"
	"github.com/mrruke12/ala-transit-scope/internal/spatial"
)

func TestRealGraph(t *testing.T) {
	routes, routeErr := os.ReadFile("../../routes.json")
	stops, stopErr := os.ReadFile("../../stops.json")
	if os.IsNotExist(routeErr) && os.IsNotExist(stopErr) {
		t.Skip("local transport JSON files are absent")
	}
	if routeErr != nil || stopErr != nil {
		t.Fatalf("read local snapshot: %v, %v", routeErr, stopErr)
	}
	d, _, err := dataset.Load(bytes.NewReader(routes), bytes.NewReader(stops))
	if err != nil {
		t.Fatal(err)
	}
	index, err := spatial.Build(d.Projection(), d.StopPoints())
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Defaults().Validate()
	if err != nil {
		t.Fatal(err)
	}
	g := mustBuild(t, d, index, c.TransferRadiusMeters)
	counts := checkTopology(t, d, g)
	w, err := g.NewWeights(c)
	if err != nil {
		t.Fatal(err)
	}
	for id := range g.EdgeCount() {
		optimistic, optOK := w.Seconds(EdgeID(id), Optimistic)
		pessimistic, pessOK := w.Seconds(EdgeID(id), Pessimistic)
		if !optOK || !pessOK || !finiteNonnegative(optimistic) ||
			!finiteNonnegative(pessimistic) || optimistic > pessimistic {
			t.Fatalf("edge %d: invalid times %g, %g", id, optimistic, pessimistic)
		}
	}
	t.Logf("%d nodes (%d physical), %d edges (Ride %d, Board %d, Alight %d, Walk %d)",
		g.NodeCount(), g.StopCount(), g.EdgeCount(), counts[Ride], counts[Board], counts[Alight], counts[Walk])
	audited := fmt.Sprintf("%x", sha256.Sum256(routes)) == "4d0023dee0f994c2003200607d8a9dde6a684e5556de215ccc8f9f0c9add2b72" &&
		fmt.Sprintf("%x", sha256.Sum256(stops)) == "2d47ecea7ab74596e13547fb2b383ce4891496c57d03d2d5eaad4c9ecfa34a6c"
	if audited && (g.NodeCount() != 22524 || g.StopCount() != 4075 || counts != [4]int{18009, 18449, 18449, 24986}) {
		t.Fatal("the audited snapshot graph has unexpected counts")
	}
}
