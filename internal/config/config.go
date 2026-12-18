// Package config validates user settings and converts them to engine units.
package config

import (
	"errors"
	"fmt"
	"math"
)

type Aggregation string

const (
	Mean         Aggregation = "mean"
	WeightedMean Aggregation = "weighted_mean"
	Max          Aggregation = "max"
)

// UserConfig uses kilometers per hour, minutes and meters. Zero workers or
// MaxCells selects automatic limits.
type UserConfig struct {
	SimplifiedWalking                        bool
	WalkKMH, BusKMH, TrolleybusKMH, MetroKMH float64
	MinWaitMinutes, MaxWaitMinutes           float64
	MaxTripMinutes                           float64
	TransferRadiusMeters, AccessRadiusMeters float64
	CellSizeMeters, WalkingFactor            float64
	Workers, MaxCells                        int
	Aggregation                              Aggregation
}

type Config struct {
	SimplifiedWalking                        bool
	WalkMPS, BusMPS, TrolleybusMPS, MetroMPS float64
	MinWaitSeconds, MaxWaitSeconds           float64
	MaxTripSeconds                           float64
	TransferRadiusMeters, AccessRadiusMeters float64
	CellSizeMeters, WalkingFactor            float64
	Workers, MaxCells                        int
	Aggregation                              Aggregation
}

func Defaults() UserConfig {
	return UserConfig{
		WalkKMH: 6, BusKMH: 30, TrolleybusKMH: 30, MetroKMH: 30,
		MinWaitMinutes: 0, MaxWaitMinutes: 15, MaxTripMinutes: 120,
		TransferRadiusMeters: 500, AccessRadiusMeters: 1000,
		CellSizeMeters: 150, WalkingFactor: 1.3,
		Workers: 0, MaxCells: 0, Aggregation: Mean,
	}
}

func (u UserConfig) Validate() (Config, error) {
	c := Config{
		SimplifiedWalking: u.SimplifiedWalking,
		WalkMPS:           u.WalkKMH / 3.6, BusMPS: u.BusKMH / 3.6,
		TrolleybusMPS: u.TrolleybusKMH / 3.6, MetroMPS: u.MetroKMH / 3.6,
		MinWaitSeconds: u.MinWaitMinutes * 60, MaxWaitSeconds: u.MaxWaitMinutes * 60,
		MaxTripSeconds:       u.MaxTripMinutes * 60,
		TransferRadiusMeters: u.TransferRadiusMeters, AccessRadiusMeters: u.AccessRadiusMeters,
		CellSizeMeters: u.CellSizeMeters, WalkingFactor: u.WalkingFactor,
		Workers: u.Workers, MaxCells: u.MaxCells, Aggregation: u.Aggregation,
	}
	var issues []error
	for _, field := range []struct {
		name    string
		value   float64
		accept  func(float64) bool
		message string
	}{
		{"WalkKMH", c.WalkMPS, positive, "must be finite and positive"},
		{"BusKMH", c.BusMPS, positive, "must be finite and positive"},
		{"TrolleybusKMH", c.TrolleybusMPS, positive, "must be finite and positive"},
		{"MetroKMH", c.MetroMPS, positive, "must be finite and positive"},
		{"MaxTripMinutes", c.MaxTripSeconds, positive, "must be finite and positive after conversion to seconds"},
		{"CellSizeMeters", c.CellSizeMeters, positive, "must be finite and positive"},
		{"MinWaitMinutes", c.MinWaitSeconds, nonnegative, "must be finite and nonnegative after conversion to seconds"},
		{"MaxWaitMinutes", c.MaxWaitSeconds, nonnegative, "must be finite and nonnegative after conversion to seconds"},
		{"TransferRadiusMeters", c.TransferRadiusMeters, nonnegative, "must be finite and nonnegative"},
		{"AccessRadiusMeters", c.AccessRadiusMeters, nonnegative, "must be finite and nonnegative"},
		{"WalkingFactor", c.WalkingFactor, func(v float64) bool { return v >= 1 && !math.IsInf(v, 0) }, "must be finite and at least 1"},
	} {
		if !field.accept(field.value) {
			issues = append(issues, fmt.Errorf("%s: %s", field.name, field.message))
		}
	}
	if c.MinWaitSeconds > c.MaxWaitSeconds {
		issues = append(issues, errors.New("MinWaitMinutes: cannot exceed MaxWaitMinutes"))
	}
	if c.Workers < 0 {
		issues = append(issues, errors.New("Workers: must be nonnegative"))
	}
	if c.MaxCells < 0 {
		issues = append(issues, errors.New("MaxCells: must be nonnegative"))
	}
	switch c.Aggregation {
	case Mean, WeightedMean, Max:
	default:
		issues = append(issues, fmt.Errorf("unknown Aggregation %q", c.Aggregation))
	}
	if len(issues) > 0 {
		return Config{}, errors.Join(issues...)
	}
	if c.SimplifiedWalking {
		c.WalkingFactor = 1
	}
	return c, nil
}

// WalkingSeconds uses the same cost for a physical transfer and a virtual walk.
// meters is the unadjusted geographic distance.
func (c Config) WalkingSeconds(meters float64) float64 {
	if c.SimplifiedWalking {
		return meters / c.WalkMPS
	}
	rate := c.WalkingFactor / c.WalkMPS
	if math.IsInf(rate, 1) {
		return (meters / c.WalkMPS) * c.WalkingFactor
	}
	return meters * rate
}

func positive(v float64) bool    { return v > 0 && !math.IsInf(v, 0) }
func nonnegative(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }
