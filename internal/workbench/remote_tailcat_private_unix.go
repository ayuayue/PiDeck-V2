//go:build !js && !android && !ios && !windows

package workbench

import "os"

func restrictTailcatDirectory(path string) error { return os.Chmod(path, 0700) }
func restrictTailcatIdentity(path string) error  { return os.Chmod(path, 0600) }
