//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"sort"
	"strings"
)

// Extend after thread/start reveals the native ID, before binding or sending.
// Existing source/logical ownership stays held if a target is already owned.
func (lease *continuationWriterLease) addBinding(ctx context.Context, st *store, binding continuationNativeBinding) error {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	return lease.addBindingLocked(ctx, st, binding)
}

// The caller holds lease.mu through target startup and binding publication.
func (lease *continuationWriterLease) addBindingLocked(ctx context.Context, st *store, binding continuationNativeBinding) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.Stat(st.dir)
	if err != nil {
		return err
	}
	if lease.closed || !os.SameFile(lease.root, root) {
		return errors.New("native writer is closed or belongs to another data root")
	}
	keys, err := continuationNativeLeaseKeys(binding)
	if err != nil {
		return err
	}
	sort.Strings(keys)
	var files []*os.File
	var added []string
	for _, key := range keys {
		if lease.keys[strings.ToLower(key)] {
			continue
		}
		file, err := st.lockContinuationResource(ctx, key)
		if err != nil {
			for _, acquired := range files {
				acquired.Close()
			}
			return err
		}
		files = append(files, file)
		added = append(added, strings.ToLower(key))
	}
	lease.files = append(lease.files, files...)
	for _, key := range added {
		lease.keys[key] = true
	}
	lease.bindings = append(lease.bindings, binding)
	return nil
}
