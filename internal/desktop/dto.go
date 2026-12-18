package desktop

import (
	"strconv"

	"github.com/mrruke12/ala-transit-scope/internal/analysis"
	"github.com/mrruke12/ala-transit-scope/internal/application"
	"github.com/mrruke12/ala-transit-scope/internal/config"
	"github.com/mrruke12/ala-transit-scope/internal/geo"
	"github.com/mrruke12/ala-transit-scope/internal/graph"
	"github.com/mrruke12/ala-transit-scope/internal/routing"
)

type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type Bounds struct {
	Min Point `json:"min"`
	Max Point `json:"max"`
}

func bounds(b geo.Bounds) Bounds { return Bounds{Min: Point(b.Min), Max: Point(b.Max)} }

type Diagnostic struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

type Limits struct {
	MaxCells            int     `json:"maxCells"`
	MaxAreaSquareMeters float64 `json:"maxAreaSquareMeters"`
	MaxResults          int     `json:"maxResults"`
	MaxGraphEdges       int     `json:"maxGraphEdges"`
	MemoryBytes         int64   `json:"memoryBytes"`
}

type Metadata struct {
	State       string       `json:"state"`
	Error       string       `json:"error"`
	Coverage    *Bounds      `json:"coverage"`
	Stops       int          `json:"stops"`
	Routes      int          `json:"routes"`
	Directions  int          `json:"directions"`
	Visits      int          `json:"visits"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Limits      Limits       `json:"limits"`
}

type Config struct {
	SimplifiedWalking    bool               `json:"simplifiedWalking"`
	WalkKMH              float64            `json:"walkKmh"`
	BusKMH               float64            `json:"busKmh"`
	TrolleybusKMH        float64            `json:"trolleybusKmh"`
	MetroKMH             float64            `json:"metroKmh"`
	MinWaitMinutes       float64            `json:"minWaitMinutes"`
	MaxWaitMinutes       float64            `json:"maxWaitMinutes"`
	MaxTripMinutes       float64            `json:"maxTripMinutes"`
	TransferRadiusMeters float64            `json:"transferRadiusMeters"`
	AccessRadiusMeters   float64            `json:"accessRadiusMeters"`
	CellSizeMeters       float64            `json:"cellSizeMeters"`
	WalkingFactor        float64            `json:"walkingFactor"`
	Workers              int                `json:"workers"`
	MaxCells             int                `json:"maxCells"`
	Aggregation          config.Aggregation `json:"aggregation"`
}

type ConfigSnapshot struct {
	Settings Config `json:"settings"`
	Revision string `json:"revision"`
}

type Target struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Point  Point   `json:"point"`
	Weight float64 `json:"weight"`
}

type AnalysisRequest struct {
	Targets        []Target           `json:"targets"`
	Area           *Bounds            `json:"area"`
	CellSizeMeters float64            `json:"cellSizeMeters"`
	MaxCells       int                `json:"maxCells"`
	Aggregation    config.Aggregation `json:"aggregation"`
	Workers        int                `json:"workers"`
	ViewRevision   string             `json:"viewRevision"`
}

type JobStatus struct {
	ID                  string  `json:"id"`
	Revision            string  `json:"revision"`
	State               string  `json:"state"`
	Stage               string  `json:"stage"`
	Done                int     `json:"done"`
	Total               int     `json:"total"`
	Fraction            float64 `json:"fraction"`
	ElapsedMilliseconds int64   `json:"elapsedMilliseconds"`
	Stale               bool    `json:"stale"`
	Error               string  `json:"error"`
}

func statusDTO(s application.Status) JobStatus {
	return JobStatus{
		ID: strconv.FormatUint(uint64(s.ID), 10), Revision: strconv.FormatUint(s.Revision, 10),
		State: string(s.State), Stage: s.Stage, Done: s.Done, Total: s.Total, Fraction: s.Fraction,
		ElapsedMilliseconds: s.Elapsed.Milliseconds(), Stale: s.Stale, Error: s.Error,
	}
}

type Grid struct {
	Width              int     `json:"width"`
	Height             int     `json:"height"`
	Bounds             Bounds  `json:"bounds"`
	OriginX            float64 `json:"originX"`
	OriginY            float64 `json:"originY"`
	StepMeters         float64 `json:"stepMeters"`
	ProjectionOrigin   Point   `json:"projectionOrigin"`
	MetersPerLonDegree float64 `json:"metersPerLonDegree"`
	MetersPerLatDegree float64 `json:"metersPerLatDegree"`
}

func gridDTO(g analysis.Grid) Grid {
	w, h := g.Dimensions()
	p := g.Projection()
	ref := p.Unproject(geo.XY{})
	scale := p.Project(geo.GeoPoint{Lat: ref.Lat + 1, Lon: ref.Lon + 1})
	return Grid{
		Width: w, Height: h, Bounds: bounds(g.Bounds()), OriginX: g.Origin().X, OriginY: g.Origin().Y,
		StepMeters: g.CellSizeMeters(), ProjectionOrigin: Point(ref),
		MetersPerLonDegree: scale.X, MetersPerLatDegree: scale.Y,
	}
}

type Scale struct {
	Available  bool    `json:"available"`
	MinSeconds float64 `json:"minSeconds"`
	MaxSeconds float64 `json:"maxSeconds"`
}

func scaleDTO(s analysis.Scale) Scale {
	return Scale{Available: s.Available, MinSeconds: s.MinSeconds, MaxSeconds: s.MaxSeconds}
}

type AnalysisResult struct {
	Status         JobStatus       `json:"status"`
	Settings       Config          `json:"settings"`
	Request        AnalysisRequest `json:"request"`
	Grid           *Grid           `json:"grid"`
	AggregateScale *Scale          `json:"aggregateScale"`
	TargetScales   []Scale         `json:"targetScales"`
	Searches       int             `json:"searches"`
}

type LayerRequest struct {
	AnalysisID  string `json:"analysisId"`
	TargetIndex int    `json:"targetIndex"`
	Scenario    string `json:"scenario"`
	Offset      int    `json:"offset"`
	Count       int    `json:"count"`
}

type LayerPage struct {
	Offset    int       `json:"offset"`
	Total     int       `json:"total"`
	Seconds   []float64 `json:"seconds"`
	Scores    []float64 `json:"scores"`
	Reachable []bool    `json:"reachable"`
}

type RoutesRequest struct {
	AnalysisID string `json:"analysisId"`
	Origin     Point  `json:"origin"`
}

type LocalizedName struct {
	RU string `json:"ru"`
	KK string `json:"kk"`
	EN string `json:"en"`
}

type Stop struct {
	ID    string        `json:"id"`
	Name  LocalizedName `json:"name"`
	Point Point         `json:"point"`
}

type RouteService struct {
	RouteID        string        `json:"routeId"`
	Name           LocalizedName `json:"name"`
	Mode           int           `json:"mode"`
	DirectionIndex int           `json:"directionIndex"`
}

type Leg struct {
	Kind     string        `json:"kind"`
	FromStop *Stop         `json:"fromStop"`
	ToStop   *Stop         `json:"toStop"`
	Service  *RouteService `json:"service"`
	Seconds  float64       `json:"seconds"`
	Meters   float64       `json:"meters"`
	Geometry []Point       `json:"geometry"`
}

type Trip struct {
	Origin       Point   `json:"origin"`
	Target       Point   `json:"target"`
	Reachable    bool    `json:"reachable"`
	TotalSeconds float64 `json:"totalSeconds"`
	WalkSeconds  float64 `json:"walkSeconds"`
	WaitSeconds  float64 `json:"waitSeconds"`
	RideSeconds  float64 `json:"rideSeconds"`
	Meters       float64 `json:"meters"`
	Boardings    int     `json:"boardings"`
	Transfers    int     `json:"transfers"`
	Legs         []Leg   `json:"legs"`
}

type RouteComparison struct {
	Target      Target `json:"target"`
	Optimistic  Trip   `json:"optimistic"`
	Pessimistic Trip   `json:"pessimistic"`
}

func stopDTO(s *graph.StopNode) *Stop {
	if s == nil {
		return nil
	}
	return &Stop{ID: strconv.FormatInt(s.StopID, 10), Name: LocalizedName(s.Name), Point: Point(s.Point)}
}

func tripDTO(t routing.Trip) Trip {
	dto := Trip{
		Origin: Point(t.Origin), Target: Point(t.Target), Reachable: t.Reachable,
		TotalSeconds: t.TotalSeconds, WalkSeconds: t.WalkSeconds, WaitSeconds: t.WaitSeconds, RideSeconds: t.RideSeconds,
		Meters: t.Meters, Boardings: t.Boardings, Transfers: t.Transfers, Legs: make([]Leg, len(t.Legs)),
	}
	for i, leg := range t.Legs {
		out := Leg{
			Kind: string(leg.Kind), FromStop: stopDTO(leg.FromStop), ToStop: stopDTO(leg.ToStop),
			Seconds: leg.Seconds, Meters: leg.Meters, Geometry: make([]Point, len(leg.Geometry)),
		}
		if leg.Service != nil {
			s := leg.Service
			out.Service = &RouteService{
				RouteID: strconv.FormatInt(s.RouteID, 10), Name: LocalizedName(s.Name),
				Mode: int(s.Mode), DirectionIndex: s.DirectionIndex,
			}
		}
		for j, point := range leg.Geometry {
			out.Geometry[j] = Point(point)
		}
		dto.Legs[i] = out
	}
	return dto
}

func targetDTO(t analysis.Target) Target {
	return Target{ID: t.ID, Name: t.Name, Point: Point(t.Point), Weight: t.Weight}
}

func analysisInput(r AnalysisRequest) analysis.Request {
	req := analysis.Request{
		Targets: make([]analysis.Target, len(r.Targets)), CellSizeMeters: r.CellSizeMeters,
		MaxCells: r.MaxCells, Aggregation: r.Aggregation, Workers: r.Workers, ViewRevision: r.ViewRevision,
	}
	if r.Area != nil {
		req.Area = &geo.Bounds{Min: geo.GeoPoint(r.Area.Min), Max: geo.GeoPoint(r.Area.Max)}
	}
	for i, t := range r.Targets {
		req.Targets[i] = analysis.Target{ID: t.ID, Name: t.Name, Point: geo.GeoPoint(t.Point), Weight: t.Weight}
	}
	return req
}

func analysisRequestDTO(r analysis.Request) AnalysisRequest {
	req := AnalysisRequest{
		Targets: make([]Target, len(r.Targets)), CellSizeMeters: r.CellSizeMeters,
		MaxCells: r.MaxCells, Aggregation: r.Aggregation, Workers: r.Workers, ViewRevision: r.ViewRevision,
	}
	if r.Area != nil {
		b := bounds(*r.Area)
		req.Area = &b
	}
	for i, target := range r.Targets {
		req.Targets[i] = targetDTO(target)
	}
	return req
}
