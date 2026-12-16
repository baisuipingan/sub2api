// Package rollout defines opt-in process roles for a same-schema rolling release.
// The normal single-instance process has no role and keeps its startup behavior.
package rollout

import (
	"fmt"
	"os"
)

type Role string

const (
	Standalone Role = ""
	Bridge     Role = "bridge"
	Primary    Role = "primary"
	Env             = "HAHACODE_ROLLOUT_ROLE"
)

func Current() Role { return Role(os.Getenv(Env)) }

func (r Role) Validate() error {
	switch r {
	case Standalone, Bridge, Primary:
		return nil
	default:
		return fmt.Errorf("invalid %s: expected bridge, primary or empty", Env)
	}
}

// StartJob leaves the shared schedules with the primary. The bridge still
// needs its per-process dispatchers, cache subscribers and billing workers.
func StartJob(start func()) {
	if Current() != Bridge {
		start()
	}
}
