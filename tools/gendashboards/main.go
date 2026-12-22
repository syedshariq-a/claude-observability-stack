// Command gendashboards writes the Grafana dashboards defined in
// internal/dashboards to deploy/dashboards as JSON. Run it with `just generate`.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/syedshariq-a/claude-observability-stack/internal/dashboards"
)

const dir = "deploy/dashboards"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gendashboards:", err)
		os.Exit(1)
	}
}

func run() error {
	all, err := dashboards.All()
	if err != nil {
		return err
	}
	for _, d := range all {
		data, err := json.MarshalIndent(d.Model, "", "  ")
		if err != nil {
			return err
		}
		// Copied into the Grafana image, whose user is not root.
		if err := os.WriteFile(filepath.Join(dir, d.File), append(data, '\n'), 0o644); err != nil { //nolint:gosec // see above
			return err
		}
	}
	return nil
}
