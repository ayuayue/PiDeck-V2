//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func continuationNativeSourceFixture(t *testing.T) (sessionContinuation, continuationSourceFiles) {
	t.Helper()
	m := continuationFixture("file-source")
	m.Revision = 1
	for i := range m.Segments {
		m.Segments[i].Binding.NativePath = filepath.Join(t.TempDir(), "native.jsonl")
		if err := os.WriteFile(m.Segments[i].Binding.NativePath, []byte("{\"native\":true}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source, err := captureContinuationSource(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m, source
}

func TestSessionContinuationSourceFilesRejectChangedNativeHistory(t *testing.T) {
	for _, action := range []string{"append", "truncate", "replace", "rewrite-tail", "missing", "binding"} {
		t.Run(action, func(t *testing.T) {
			m, source := continuationNativeSourceFixture(t)
			path := m.Segments[0].Binding.NativePath
			switch action {
			case "append":
				file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := file.WriteString("{}\n")
				closeErr := file.Close()
				if err := errors.Join(writeErr, closeErr); err != nil {
					t.Fatal(err)
				}
			case "truncate":
				if err := os.Truncate(path, 0); err != nil {
					t.Fatal(err)
				}
			case "replace":
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("{\"native\":true}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "rewrite-tail":
				info := source.files[0].info
				if err := os.WriteFile(path, []byte("{\"native\":null}\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "binding":
				m.Segments[0].Binding.Profile = "another-profile"
			}
			if err := source.check(context.Background(), m); !errors.Is(err, errContinuationSourceChanged) {
				t.Fatalf("source change was not rejected: %v", err)
			}
		})
	}
}

func TestSessionContinuationSourceFilesCheckArchivedSegmentsAndRejectIncompleteObservation(t *testing.T) {
	m, _ := continuationNativeSourceFixture(t)
	other := m.Segments[0]
	other.ID, other.Binding.NativeSessionID = "archived", "archived-native"
	other.Binding.NativePath = filepath.Join(t.TempDir(), "archived.jsonl")
	if err := os.WriteFile(other.Binding.NativePath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m.Segments = append([]continuationSegment{other}, m.Segments...)
	source, err := captureContinuationSource(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.check(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other.Binding.NativePath, []byte("{}\n{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := source.check(context.Background(), m); !errors.Is(err, errContinuationSourceChanged) {
		t.Fatalf("archived source changed: %v", err)
	}
	for _, action := range []string{"no-path", "partial", "directory", "pending", "cancelled", "empty-observation"} {
		t.Run(action, func(t *testing.T) {
			m, _ := continuationNativeSourceFixture(t)
			ctx := context.Background()
			switch action {
			case "no-path":
				m.Segments[0].Binding.NativePath = ""
			case "partial":
				if err := os.WriteFile(m.Segments[0].Binding.NativePath, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				m.Segments[0].Binding.NativePath = t.TempDir()
			case "pending":
				m.PendingHandoffID = "pending"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "empty-observation":
				if err := (continuationSourceFiles{}).check(ctx, m); err == nil {
					t.Fatal("accepted an observation without native files")
				}
				return
			}
			if _, err := captureContinuationSource(ctx, m, nil); err == nil {
				t.Fatal("accepted an unusable native source")
			}
		})
	}
}
