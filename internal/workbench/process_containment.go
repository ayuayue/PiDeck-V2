//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

var errContainedExecutionInterrupted = errors.New("contained execution required forced termination; candidate completion is unconfirmed")

// processContainment is evidence about the full owned execution. A nil
// containment means only the root process is observable on this platform.
type processContainment interface {
	prepareStop() error
	wait(context.Context) error
	completed(context.Context) error
	stop(context.Context) error
}

// A closed transport can precede the root's exit. Observe its natural teardown
// before escalating, within a separate bounded cleanup budget. This does not
// replace the worker's normal background-work completion phase.
func stopContainedExecution(owner processContainment) error {
	grace, endGrace := context.WithTimeout(context.Background(), time.Second)
	err := owner.wait(grace)
	endGrace()
	if err == nil {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return owner.stop(cleanup)
}
