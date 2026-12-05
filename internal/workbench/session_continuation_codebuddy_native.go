//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Matches the native workspace directory encoding, including its UTF-8 byte
// limits. Do not use the history preview's lossy cwd fallback as identity.
func continuationCodeBuddyProject(cwd string) string {
	var b strings.Builder
	dash := false
	for _, r := range cwd {
		if r == '/' || r == '\\' || r == ':' || r == '-' {
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		} else {
			b.WriteRune(r)
			dash = false
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) <= 255 {
		return name
	}
	var hash uint32 = 5381
	for _, v := range []byte(name) {
		hash = hash*33 ^ uint32(v)
	}
	end := 0
	for end < len(name) {
		_, n := utf8.DecodeRuneInString(name[end:])
		if end+n > 180 {
			break
		}
		end += n
	}
	return name[:end] + "-" + strconv.FormatUint(uint64(hash), 36)
}

func (plan *continuationCodeBuddyPlan) projectDirectory() (string, error) {
	path := filepath.Join(plan.home, "projects", continuationCodeBuddyProject(plan.selection.Cwd))
	resolved, err := continuationScopePath(path)
	if err != nil || !samePath(path, resolved) {
		return "", errors.New("CodeBuddy project directory escaped its prepared scope")
	}
	return path, nil
}

func (plan *continuationCodeBuddyPlan) checkBinding(binding continuationNativeBinding) error {
	if err := plan.checkScope(); err != nil {
		return err
	}
	selection := continuationBackendSelection{Target: binding.Target, Driver: binding.Driver, Preset: binding.Preset,
		Profile: binding.Profile, Cwd: binding.Cwd}
	if selection != plan.selection || !validContinuationID(binding.NativeSessionID) || strings.HasPrefix(binding.NativeSessionID, "agent-") {
		return errContinuationConflict
	}
	dir, err := plan.projectDirectory()
	if err != nil {
		return err
	}
	expected := filepath.Join(dir, binding.NativeSessionID+".jsonl")
	resolved, err := continuationScopePath(binding.NativePath)
	if err != nil || !samePath(binding.NativePath, expected) || !samePath(resolved, expected) {
		return errContinuationConflict
	}
	return nil
}

// Capture names before launching. Even an empty old file must not be adopted as
// a new session. This observes our scope; it does not lock an external CLI.
func (plan *continuationCodeBuddyPlan) startupFiles() (map[string]bool, error) {
	dir, err := plan.projectDirectory()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	files := make(map[string]bool, len(entries))
	for _, entry := range entries {
		files[strings.ToLower(entry.Name())] = true
	}
	return files, nil
}

func (plan *continuationCodeBuddyPlan) startupBinding(ctx context.Context, id string, before map[string]bool) (continuationNativeBinding, continuationNativeFile, error) {
	var binding continuationNativeBinding
	var observation continuationNativeFile
	if !validContinuationID(id) || strings.HasPrefix(id, "agent-") || before[strings.ToLower(id+".jsonl")] {
		return binding, observation, errors.New("CodeBuddy did not create a fresh root session")
	}
	dir, err := plan.projectDirectory()
	if err != nil {
		return binding, observation, err
	}
	path := filepath.Join(dir, id+".jsonl")
	info, err := os.Lstat(path)
	if err != nil {
		return binding, observation, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return binding, observation, errors.New("CodeBuddy startup transcript is not a small regular file")
	}
	observation, err = readContinuationNativeFile(ctx, path)
	if err != nil {
		return binding, observation, err
	}
	file, err := os.Open(path)
	if err != nil {
		return binding, observation, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !os.SameFile(info, observation.info) ||
		info.Size() != observation.info.Size() || !info.ModTime().Equal(observation.info.ModTime()) ||
		opened.Size() != info.Size() || !opened.ModTime().Equal(info.ModTime()) {
		return binding, observation, errContinuationSourceChanged
	}
	decoder := json.NewDecoder(io.LimitReader(file, (1<<20)+1))
	records := 0
	for {
		var meta struct {
			Type      string `json:"type"`
			SessionID string `json:"sessionId"`
			Cwd       string `json:"cwd"`
		}
		if err := ctx.Err(); err != nil {
			return binding, observation, err
		}
		if err := decoder.Decode(&meta); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return binding, observation, err
		}
		records++
		if meta.Type != "session-meta" || meta.SessionID != id || (meta.Cwd != "" && (!filepath.IsAbs(meta.Cwd) || !samePath(meta.Cwd, plan.selection.Cwd))) {
			return binding, observation, errors.New("CodeBuddy new session contains foreign or active history")
		}
	}
	if info.Size() != 0 && records == 0 {
		return binding, observation, errors.New("CodeBuddy startup transcript has no metadata records")
	}
	binding = continuationNativeBinding{Driver: "acp", Preset: "codebuddy", Profile: plan.selection.Profile,
		Cwd: plan.selection.Cwd, NativeSessionID: id, NativePath: path}
	return binding, observation, nil
}

func checkContinuationCodeBuddyFile(ctx context.Context, before continuationNativeFile) error {
	after, err := readContinuationNativeFile(ctx, before.path)
	if err != nil {
		return err
	}
	info, err := os.Lstat(before.path)
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, after.info) || !os.SameFile(before.info, after.info) ||
		before.info.Size() != after.info.Size() || !before.info.ModTime().Equal(after.info.ModTime()) || before.tail != after.tail {
		return errContinuationSourceChanged
	}
	return nil
}
