//go:build !js && !android && !ios

package workbench

import "context"

// processContainment is evidence about the full owned execution. A nil
// containment means only the root process is observable on this platform.
type processContainment interface {
	prepareStop() error
	wait(context.Context) error
	stop(context.Context) error
}
