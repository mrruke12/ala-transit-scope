package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mrruke12/ala-transit-scope/internal/dataset"
)

// An explicit directory takes precedence. Packaged apps use the executable's
// sidecars and development can use the project working directory.
func loadDataset(directory string) (*dataset.Dataset, []dataset.Diagnostic, error) {
	dirs := []string{directory}
	if directory == "" {
		dirs = nil
		if exe, err := os.Executable(); err == nil {
			dirs = append(dirs, filepath.Dir(exe))
		}
		if cwd, err := os.Getwd(); err == nil && !slices.Contains(dirs, cwd) {
			dirs = append(dirs, cwd)
		}
	}
	for _, dir := range dirs {
		routesPath, stopsPath := filepath.Join(dir, "routes.json"), filepath.Join(dir, "stops.json")
		_, routeErr := os.Stat(routesPath)
		_, stopErr := os.Stat(stopsPath)
		if errors.Is(routeErr, fs.ErrNotExist) && errors.Is(stopErr, fs.ErrNotExist) {
			continue
		}
		routes, err := os.Open(routesPath)
		if err != nil {
			return nil, nil, fmt.Errorf("open routes.json: %w", err)
		}
		defer routes.Close()
		stops, err := os.Open(stopsPath)
		if err != nil {
			return nil, nil, fmt.Errorf("open stops.json: %w", err)
		}
		defer stops.Close()
		return dataset.Load(routes, stops)
	}
	return nil, nil, fmt.Errorf("routes.json and stops.json are required together in %s", strings.Join(dirs, " or "))
}

func datasetMetadata(d *dataset.Dataset, diagnostics []dataset.Diagnostic) Metadata {
	b := bounds(d.Bounds())
	m := Metadata{State: "ready", Coverage: &b, Stops: len(d.StopPoints())}
	routes := d.Routes()
	m.Routes = len(routes)
	for _, r := range routes {
		m.Directions += len(r.Directions)
		for _, direction := range r.Directions {
			m.Visits += len(direction.Stops)
		}
	}
	counts := make(map[string]int)
	for _, entry := range diagnostics {
		counts[entry.Code]++
	}
	keys := make([]string, 0, len(counts))
	for code := range counts {
		keys = append(keys, code)
	}
	slices.Sort(keys)
	m.Diagnostics = make([]Diagnostic, 0, len(keys))
	for _, code := range keys {
		m.Diagnostics = append(m.Diagnostics, Diagnostic{Code: code, Count: counts[code]})
	}
	return m
}
