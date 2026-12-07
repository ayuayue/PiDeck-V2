//go:build !windows && !js && !android && !ios

package workbench

import "os/exec"

// Other desktop platforms retain root-process supervision until their native
// containment adapter can provide an authoritative descendant stop receipt.
func startDelegatedProcess(cmd *exec.Cmd) (processContainment, error) {
	return nil, cmd.Start()
}
