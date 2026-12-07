//go:build !js && !android && !ios

package workbench

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionContinuationDiscoveryRequiresNativeScope(t *testing.T) {
	m := continuationFixture("logical")
	meta := sessionMeta{ID: m.Segments[0].Binding.NativeSessionID, Cwd: "/project", File: "/native/pi.jsonl"}
	if !continuationMatchesMeta(m, meta, target{}) {
		t.Fatal("matching pi source was not claimed")
	}
	other := meta
	other.File = "/other-profile/pi.jsonl"
	if continuationMatchesMeta(m, other, target{}) {
		t.Fatal("matching pi ID claimed another profile's file")
	}
	m.Segments[0].Binding.Target = "elsewhere"
	if continuationMatchesMeta(m, meta, target{}) {
		t.Fatal("pi discovery ignored the execution target")
	}
	m.Segments[0].Binding = continuationNativeBinding{Driver: codexNativeID, Preset: codexNativeID,
		Profile: "account-home", Cwd: "/project", NativeSessionID: "native-c1", NativePath: "/home-a/codex.jsonl"}
	row := nativeAgentSession{PresetID: "codex", SessionID: "native-c1", Cwd: "/project", path: "/home-a/codex.jsonl"}
	if !continuationMatchesNative(m, row, target{}) {
		t.Fatal("matching native Codex file was not claimed")
	}
	cases := map[string]func(*nativeAgentSession){
		"profile":   func(r *nativeAgentSession) { r.path = "/home-b/codex.jsonl" },
		"no proof":  func(r *nativeAgentSession) { r.path = "" },
		"cwd":       func(r *nativeAgentSession) { r.Cwd = "/other-project" },
		"native id": func(r *nativeAgentSession) { r.SessionID = "another-id" },
		"preset":    func(r *nativeAgentSession) { r.PresetID = "codebuddy" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			other := row
			change(&other)
			if continuationMatchesNative(m, other, target{}) {
				t.Fatal("unproven native identity was claimed")
			}
		})
	}
	arch := acpArchive{ID: "saved-archive-id", Preset: codexNativeID, ACPSessionID: row.SessionID, Cwd: row.Cwd}
	if continuationMatchesArchive(m, arch) {
		t.Fatal("archive without an explicit alias was claimed by SID alone")
	}
	m.Segments[0].Aliases = []string{arch.ID}
	if !continuationMatchesArchive(m, arch) {
		t.Fatal("explicit matching archive alias was not claimed")
	}
	arch.Cwd = "/other-project"
	if continuationMatchesArchive(m, arch) {
		t.Fatal("archive alias overrode the workspace scope")
	}
}

func TestSessionContinuationCatalogRejectsAmbiguousOwners(t *testing.T) {
	first := continuationFixture("first")
	second := continuationFixture("second")
	for _, manifests := range [][]sessionContinuation{{first, second}, {second, first}} {
		failed := continuationClaimErrors(manifests)
		if failed[first.SessionID] == nil || failed[second.SessionID] == nil {
			t.Fatal("catalog order chose one owner for the same native source")
		}
	}
	second.Segments[0].Binding.NativeSessionID = "native-p2"
	second.Segments[0].Aliases = []string{first.SessionID}
	if len(continuationClaimErrors([]sessionContinuation{first, second})) != 2 {
		t.Fatal("one manifest claimed another logical ID as an alias")
	}
	first.Segments[0].Binding = continuationNativeBinding{Driver: codexNativeID, Preset: codexNativeID,
		Profile: "profile-a", Cwd: "/project", NativeSessionID: "same-native-id"}
	second.Segments[0].Binding = first.Segments[0].Binding
	second.Segments[0].Binding.Profile = "profile-b"
	second.Segments[0].Aliases = nil
	if failed := continuationClaimErrors([]sessionContinuation{first, second}); len(failed) != 0 {
		t.Fatalf("independent native profiles were conflated: %v", failed)
	}
	first.Segments[0].Binding.NativePath = "/shared/codex.jsonl"
	second.Segments[0].Binding.NativePath = first.Segments[0].Binding.NativePath
	if failed := continuationClaimErrors([]sessionContinuation{first, second}); len(failed) != 2 {
		t.Fatal("different profile labels chose two owners for the same native file")
	}
}

func TestSessionContinuationSegmentsAreNotAgentTreeNodes(t *testing.T) {
	m := continuationFixture("logical")
	m.Segments[0].Aliases = []string{"archive-alias"}
	parent := &session{ID: m.SessionID, continuation: &m}
	child := &session{ID: "native-child", Parent: m.Segments[0].Binding.NativePath}
	worker := &session{ID: "host-worker", orchestrationID: "workflow-1"}
	fork := &session{ID: "native-fork"}
	parents := sessionParents([]*session{parent, child, worker, fork},
		map[string]sessionLink{worker.ID: {Parent: "archive-alias"}},
		map[string]string{fork.ID: m.Segments[0].Binding.NativeSessionID})
	want := map[string]string{child.ID: parent.ID, worker.ID: parent.ID, fork.ID: parent.ID}
	if !reflect.DeepEqual(parents, want) {
		t.Fatalf("agent tree = %v, want %v", parents, want)
	}
	if worker.orchestrationID != "workflow-1" {
		t.Fatal("tree resolution changed worker ownership")
	}
}

func TestSessionContinuationTreeResolvesParentHeaderIDs(t *testing.T) {
	m := continuationFixture("logical")
	m.Segments = append(m.Segments, continuationSegment{ID: "s2", Binding: continuationNativeBinding{
		Driver: codexNativeID, Preset: codexNativeID, Cwd: m.Workspace,
		Profile: "codex-home", NativeSessionID: "native-codex", NativePath: "/native/codex.jsonl",
	}, Aliases: []string{"codex-archive"}})
	m.ActiveSegmentID = "s2"
	parent := &session{ID: m.SessionID, continuation: &m}
	sibling := &session{ID: "other-agent"}
	for _, tc := range []struct{ name, header, want string }{
		{"pi-native-id", m.Segments[0].Binding.NativeSessionID, parent.ID},
		{"registered-archive-alias", "codex-archive", parent.ID},
		{"logical-id", parent.ID, parent.ID},
		{"independent-session-id", sibling.ID, sibling.ID},
		{"unregistered-provider-id", "native-codex", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			child := &session{ID: "child", Parent: tc.header}
			list := []*session{parent, sibling, child}
			parents := sessionParents(list, nil, nil)
			if got := parents[child.ID]; got != tc.want {
				t.Fatalf("parent for header %q = %q, want %q", tc.header, got, tc.want)
			}
			forest := buildSessionForest(list, parents)
			if tc.want == "" {
				if got := ids(forest.roots); !reflect.DeepEqual(got, []string{parent.ID, sibling.ID, child.ID}) {
					t.Fatalf("unresolved child moved from the roots: %v", got)
				}
			} else if got := ids(forest.kids[tc.want]); !reflect.DeepEqual(got, []string{child.ID}) {
				t.Fatalf("children under %q = %v, want [%s]", tc.want, got, child.ID)
			}
		})
	}
}

func TestSessionContinuationHistoryReadsEveryPageWithStableSourceIDs(t *testing.T) {
	st := &store{dir: t.TempDir()}
	m := continuationFixture("logical")
	for i := 0; i < continuationPageTurns+2; i++ {
		if _, err := st.appendContinuationTurn(m.SessionID, "s1", continuationProjectionFixture(fmt.Sprint(i))); err != nil {
			t.Fatal(err)
		}
	}
	m.Segments[0].FirstTurn, m.Segments[0].LastTurn = "0", fmt.Sprint(continuationPageTurns+1)
	before, err := st.readContinuationHistory(context.Background(), m)
	if err != nil || len(before) != continuationPageTurns+2 {
		t.Fatalf("combined pages = %d, %v", len(before), err)
	}
	reopened := &store{dir: filepath.Clean(st.dir)}
	after, err := reopened.readContinuationHistory(context.Background(), m)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("restart changed timeline identities or source references")
	}
	if before[128].continuationSource.TurnID != "128" {
		t.Fatal("second page lost its original provider-local turn ID")
	}
}
