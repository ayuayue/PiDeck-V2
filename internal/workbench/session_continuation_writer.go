//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// This is kernel ownership, not a persisted runtime status. Hold it through
// native startup, writes and confirmed process retirement. Close must not be
// called merely because a foreground reply ended while native work remains.
type continuationWriterLease struct {
	mu        sync.Mutex
	root      os.FileInfo
	sessionID string
	bindings  []continuationNativeBinding
	files     []*os.File
	keys      map[string]bool
	closed    bool
	// Minted only while publishing a fresh native preparation under mu.
	// Every target launcher consumes it before attempting process creation.
	unstarted continuationSwitchToken
	// Protected by mu: replacing a plan does not authorize another process attempt.
	launchHandoffID string
}

func (s *store) acquireContinuationWriter(ctx context.Context, sessionID string, bindings []continuationNativeBinding) (*continuationWriterLease, error) {
	if !validContinuationID(sessionID) || len(bindings) == 0 {
		return nil, errors.New("native writer requires a logical and native identity")
	}
	root, err := os.Stat(s.dir)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{strings.ToLower("runtime\x00" + sessionID): true}
	for _, binding := range bindings {
		nativeKeys, err := continuationNativeLeaseKeys(binding)
		if err != nil {
			return nil, err
		}
		for _, key := range nativeKeys {
			keys[strings.ToLower(key)] = true
		}
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	lease := &continuationWriterLease{root: root, sessionID: sessionID, bindings: append([]continuationNativeBinding(nil), bindings...), keys: keys}
	for _, key := range ordered {
		file, err := s.lockContinuationResource(ctx, key)
		if err != nil {
			lease.Close()
			return nil, err
		}
		lease.files = append(lease.files, file)
	}
	return lease, nil
}

func continuationNativeLeaseKeys(binding continuationNativeBinding) ([]string, error) {
	if binding.Target != "" || strings.TrimSpace(binding.Driver) == "" || strings.TrimSpace(binding.Profile) == "" ||
		strings.TrimSpace(binding.Cwd) == "" || strings.TrimSpace(binding.NativeSessionID) == "" {
		return nil, errors.New("native writer requires a complete local binding")
	}
	// Native IDs belong to a driver/profile, not a preset name or cwd. Two
	// presets or workspaces must not write the same underlying native session.
	raw, err := json.Marshal([]string{binding.Driver, binding.Profile, binding.NativeSessionID})
	if err != nil {
		return nil, err
	}
	keys := []string{"native\x00" + string(raw)}
	if binding.NativePath != "" {
		path, err := filepath.Abs(binding.NativePath)
		if err != nil {
			return nil, err
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			path = resolved
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if runtime.GOOS == "windows" {
			path = strings.ToLower(path)
		}
		keys = append(keys, "native-path\x00"+filepath.Clean(path))
	}
	return keys, nil
}

func (lease *continuationWriterLease) Close() error {
	if lease == nil {
		return nil
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.closed {
		return nil
	}
	lease.closed = true
	var err error
	for i := len(lease.files) - 1; i >= 0; i-- {
		err = errors.Join(err, lease.files[i].Close())
	}
	lease.files = nil
	return err
}

// The caller holds lease.mu. Exact bindings fence accidental use by another
// account/cwd/session even when conservative native lock keys overlap.
func (lease *continuationWriterLease) validate(st *store, c continuationSwitch) error {
	var bindings []continuationNativeBinding
	for _, id := range []string{c.Handoff.SourceSegmentID, c.Handoff.TargetSegmentID} {
		for _, segment := range c.Manifest.Segments {
			if segment.ID == id {
				bindings = append(bindings, segment.Binding)
			}
		}
	}
	if len(bindings) != 2 {
		return errors.New("native writer switch is missing a binding")
	}
	return lease.validateBindings(st, c.Manifest.SessionID, bindings)
}

// The launcher checks the source before the new target native ID exists.
func (lease *continuationWriterLease) validateBindings(st *store, sessionID string, bindings []continuationNativeBinding) error {
	if lease.closed || lease.sessionID != sessionID {
		return errors.New("native writer lease is closed or belongs to another session")
	}
	root, err := os.Stat(st.dir)
	if err != nil {
		return err
	}
	if !os.SameFile(lease.root, root) {
		return errors.New("native writer belongs to another data root")
	}
	for _, binding := range lease.bindings {
		keys, err := continuationNativeLeaseKeys(binding)
		if err != nil {
			return err
		}
		for _, key := range keys {
			if !lease.keys[strings.ToLower(key)] {
				return errors.New("native writer source path changed")
			}
		}
	}
	for _, expected := range bindings {
		found := false
		for _, binding := range lease.bindings {
			found = found || binding == expected
		}
		if !found {
			return errors.New("native writer does not cover the switch bindings")
		}
	}
	return nil
}
