//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const legacyMigrationFile = "legacy-migration.json"

type legacyMigrationRecord struct {
	Version  int       `json:"version"`
	Status   string    `json:"status"`
	Source   string    `json:"source,omitempty"`
	Started  time.Time `json:"started,omitempty"`
	Finished time.Time `json:"finished,omitempty"`
	Imported int       `json:"imported"`
	Skipped  int       `json:"skipped"`
	Files    int       `json:"files"`
	Error    string    `json:"error,omitempty"`
}

type legacyMigrationResult struct {
	Record   legacyMigrationRecord
	Snapshot legacySnapshot
	Titles   map[string]string
	Pinned   []string
	Err      error
}

func readLegacyMigration(dir string) (legacyMigrationRecord, error) {
	var record legacyMigrationRecord
	err := readLegacyJSON(filepath.Join(dir, legacyMigrationFile), &record)
	if err == nil && ((record.Version != 0 && record.Version != 1 && record.Version != 2) || (record.Status != "" && record.Version == 0)) {
		err = errors.New("unsupported migration record version")
	}
	if err == nil && record.Status != "" && !slices.Contains([]string{"running", "completed", "failed", "not-found"}, record.Status) {
		err = errors.New("invalid migration record status")
	}
	return record, err
}

func saveLegacyMigration(dir string, record legacyMigrationRecord) error {
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, legacyMigrationFile), raw, 0o600)
}

func legacyMigrationCandidates() []string {
	if explicit := os.Getenv("PIDECK_V2_LEGACY_HOME"); explicit != "" {
		return []string{explicit}
	}
	// An explicit V2 home is also used for tests and portable isolation.
	// It must not silently import the machine's unrelated Electron profile.
	if os.Getenv("PIDECK_V2_HOME") != "" {
		return nil
	}
	var candidates []string
	if executable, err := os.Executable(); err == nil {
		for _, name := range []string{"data", "data-channel-dev"} {
			candidates = append(candidates, filepath.Join(filepath.Dir(executable), name))
		}
	}
	if root, err := os.UserConfigDir(); err == nil {
		for _, name := range []string{"PiDeck", "pi-desktop", "PiDeck-channel-dev"} {
			candidates = append(candidates, filepath.Join(root, name))
		}
	}
	return candidates
}

func findLegacyMigrationSource(candidates []string, destination string) (string, error) {
	for _, candidate := range candidates {
		root, err := filepath.Abs(candidate)
		if err != nil {
			return "", err
		}
		if pathWithin(root, destination) || pathWithin(destination, root) {
			continue
		}
		info, err := os.Stat(root)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", err
		}
		realDestination, err := filepath.EvalSymlinks(destination)
		if err != nil {
			return "", err
		}
		if pathWithin(realRoot, realDestination) || pathWithin(realDestination, realRoot) {
			continue
		}
		for _, name := range []string{"projects.json", "chat-path.json", "session-catalog.json"} {
			if _, err := os.Stat(filepath.Join(root, name)); err == nil {
				return root, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
	}
	return "", nil
}

// pathWithin includes equality and uses the platform's path identity rules.
func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(pathKey(root), pathKey(path))
	return err == nil && rel != ".." && !filepath.IsAbs(rel) &&
		(len(rel) < 3 || rel[:3] != ".."+string(filepath.Separator))
}

// runLegacyMigration reads metadata and compatible text settings. Publishing
// projects and saving the terminal marker wait for the UI to merge concurrent edits.
func runLegacyMigration(ctx context.Context, st *store, source string, progress func(sessionTransferState)) legacyMigrationResult {
	result := legacyMigrationResult{Record: legacyMigrationRecord{Version: 2, Status: "running", Source: source, Started: time.Now().UTC()}}
	fail := func(err error) legacyMigrationResult { result.Err = err; return result }
	if pathWithin(source, st.dir) || pathWithin(st.dir, source) {
		return fail(errors.New("legacy source overlaps the destination"))
	}
	if err := saveLegacyMigration(st.dir, result.Record); err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	snapshot, err := readLegacySnapshot(source)
	if err != nil {
		return fail(err)
	}
	result.Snapshot = snapshot
	progress(sessionTransferState{Kind: "legacy", Status: "saving", Source: source, Visible: true})
	// History remains owned by its original store. Import catalog metadata
	// without scanning or copying sessions or the old chat workspace.
	result.Titles, result.Pinned = snapshot.sessionMetadata()
	result.Err = migrateLegacyTextSettings(source, st.dir)
	if err := ctx.Err(); err != nil {
		result.Err = err
	}
	return result
}
