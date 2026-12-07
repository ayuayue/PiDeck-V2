//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationHistoryValidatesCommittedReferences(t *testing.T) {
	for _, count := range []int{2, continuationPageTurns + 1} {
		for _, scenario := range []string{"truncated-tail", "empty-journal", "wrong-first", "unchanged", "unpublished-suffix", "unpublished-journal"} {
			t.Run(fmt.Sprintf("%d-turns/%s", count, scenario), func(t *testing.T) {
				turns := make([]turn, count)
				for i := range turns {
					turns[i] = turn{ID: fmt.Sprintf("turn-%03d", i), Prompt: fmt.Sprintf("prompt %d", i), Final: fmt.Sprintf("answer %d", i), Status: chat.Completed}
				}
				st, m, _ := continuationContextFixture(t, turns...)
				m.Segments[0].FirstTurn, m.Segments[0].LastTurn = turns[0].ID, turns[count-1].ID
				file := projectionFile(st, m.SessionID, m.Segments[0].ID)
				journal, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				wantRows, wantConflict := count, false
				switch scenario {
				case "truncated-tail":
					journal = bytes.Join(bytes.SplitAfter(journal, []byte("\n"))[:count-1], nil)
					wantRows, wantConflict = count-1, true
				case "empty-journal":
					journal = nil
					wantRows, wantConflict = 0, true
				case "wrong-first":
					m.Segments[0].FirstTurn = turns[1].ID
					wantConflict = true
				case "unpublished-suffix":
					m.Segments[0].LastTurn = turns[0].ID
				case "unpublished-journal":
					m.Segments[0].FirstTurn, m.Segments[0].LastTurn = "", ""
				}
				m, err = st.saveSessionContinuation(m)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "truncated-tail" || scenario == "empty-journal" {
					if err := os.WriteFile(file, journal, 0600); err != nil {
						t.Fatal(err)
					}
				}
				manifestFile := filepath.Join(st.dir, "session-continuations", m.SessionID, "manifest.json")
				manifest, err := os.ReadFile(manifestFile)
				if err != nil {
					t.Fatal(err)
				}
				var previous []turn
				for attempt := 0; attempt < 2; attempt++ {
					history, err := (&store{dir: st.dir}).readContinuationHistoryForLoad(context.Background(), m)
					if wantConflict && !errors.Is(err, errContinuationConflict) {
						t.Fatalf("missing committed history loaded without conflict: rows=%d err=%v", len(history), err)
					}
					if !wantConflict && err != nil {
						t.Fatalf("valid committed prefix rejected: %v", err)
					}
					if len(history) != wantRows {
						t.Fatalf("readable history = %d, want %d", len(history), wantRows)
					}
					for i, row := range history {
						if row.continuationSource == nil || row.continuationSource.TurnID != turns[i].ID || row.Prompt != turns[i].Prompt || row.Final != turns[i].Final {
							t.Fatalf("readable history changed at %d: %+v", i, row)
						}
					}
					if attempt != 0 && !reflect.DeepEqual(history, previous) {
						t.Fatal("reopening changed the same readable history")
					}
					previous = history
					gotManifest, err := os.ReadFile(manifestFile)
					if err != nil || !bytes.Equal(gotManifest, manifest) {
						t.Fatalf("history load changed manifest: %v", err)
					}
					gotJournal, err := os.ReadFile(file)
					if err != nil || !bytes.Equal(gotJournal, journal) {
						t.Fatalf("history load changed journal: %v", err)
					}
				}
			})
		}
	}
}
