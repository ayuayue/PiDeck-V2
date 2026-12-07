//go:build !windows && !js && !android && !ios

package workbench

func continuationCodexNativePath(path string) (string, error) {
	return continuationScopePath(path)
}
