package config

import (
	"math"
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	c, err := Defaults().Validate()
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(c.WalkMPS-6.0/3.6) > 1e-12 || math.Abs(c.BusMPS-30.0/3.6) > 1e-12 ||
		math.Abs(c.TrolleybusMPS-30.0/3.6) > 1e-12 || math.Abs(c.MetroMPS-30.0/3.6) > 1e-12 ||
		c.MinWaitSeconds != 0 || c.MaxWaitSeconds != 900 || c.MaxTripSeconds != 7200 ||
		c.TransferRadiusMeters != 500 || c.AccessRadiusMeters != 1000 ||
		c.CellSizeMeters != 150 || c.WalkingFactor != 1.3 || c.Aggregation != Mean ||
		c.Workers != 0 || c.MaxCells != 0 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		field string
		edit  func(*UserConfig)
	}{
		{"WalkKMH", func(c *UserConfig) { c.WalkKMH = 0 }},
		{"BusKMH", func(c *UserConfig) { c.BusKMH = -1 }},
		{"TrolleybusKMH", func(c *UserConfig) { c.TrolleybusKMH = math.Inf(1) }},
		{"MetroKMH", func(c *UserConfig) { c.MetroKMH = math.NaN() }},
		{"MinWaitMinutes", func(c *UserConfig) { c.MinWaitMinutes = 16 }},
		{"MaxWaitMinutes", func(c *UserConfig) { c.MaxWaitMinutes = -1 }},
		{"MaxTripMinutes", func(c *UserConfig) { c.MaxTripMinutes = math.MaxFloat64 }},
		{"TransferRadiusMeters", func(c *UserConfig) { c.TransferRadiusMeters = -1 }},
		{"AccessRadiusMeters", func(c *UserConfig) { c.AccessRadiusMeters = math.Inf(1) }},
		{"CellSizeMeters", func(c *UserConfig) { c.CellSizeMeters = 0 }},
		{"WalkingFactor", func(c *UserConfig) { c.WalkingFactor = .99 }},
		{"Workers", func(c *UserConfig) { c.Workers = -1 }},
		{"MaxCells", func(c *UserConfig) { c.MaxCells = -1 }},
		{"Aggregation", func(c *UserConfig) { c.Aggregation = "unknown" }},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			u := Defaults()
			tc.edit(&u)
			if _, err := u.Validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("validation error for %s = %v", tc.field, err)
			}
		})
	}
	u := Defaults()
	u.TransferRadiusMeters, u.AccessRadiusMeters = 0, 0
	u.MinWaitMinutes, u.MaxWaitMinutes = 5, 5
	u.WalkingFactor, u.Aggregation = 1, WeightedMean
	if c, err := u.Validate(); err != nil || c.MinWaitSeconds != 300 {
		t.Fatalf("valid boundary values: %+v, %v", c, err)
	}
}

func TestSimplifiedWalkingUsesUnadjustedStraightDistance(t *testing.T) {
	u := Defaults()
	u.SimplifiedWalking = true
	c, err := u.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if !c.SimplifiedWalking || c.WalkingFactor != 1 || math.Abs(c.WalkingSeconds(100)-100/c.WalkMPS) > 1e-12 {
		t.Fatalf("simple walking is not straight-distance cost: %+v", c)
	}
	if Defaults().SimplifiedWalking {
		t.Fatal("OSM must remain the default")
	}
}
