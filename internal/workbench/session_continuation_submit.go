//go:build !js && !android && !ios

package workbench

import (
	"context"
	"crypto/rand"
	"errors"
	"os/exec"
	"slices"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// The menu only records a choice. The first send takes ownership of the old
// runtime before yielding, then prepares and sends one durable handoff.
func (a *app) submitContinuationSwitch(s *session, text string, images []remotewire.Image, plan bool) string {
	if !a.canContinueAcrossBackends(s) || s.continuationNext == nil || plan || modeOn(s, modeGoal) || s.personaID != "" {
		return ""
	}
	if _, err := a.continuationSourceState(s, 1); err != nil {
		return ""
	}
	if ws := a.workspaceFor(s.Target, s.WS); ws != nil && !a.projectTrusted(ws) {
		return ""
	}
	choice := *s.continuationNext
	if choice.backend == "acp" && (choice.preset != codexNativeID || choice.command == "") {
		return ""
	}
	live := s.continuationLive
	if live == nil {
		live = &continuationLiveSession{store: a.st}
		s.continuationLive = live
	}
	live.generation++
	live.busy = true
	ctx, cancel := context.WithCancel(a.lifetime)
	live.cancel = cancel
	done := make(chan struct{})
	live.operation = done
	segmentID := "segment-" + rand.Text()
	var manifest sessionContinuation
	if s.continuation != nil {
		manifest = *s.continuation
		segmentID = manifest.ActiveSegmentID
	}
	previous := live.journal
	owner := a.retainContinuationOwner(s, segmentID)
	initialHistory := cloneTranscriptTurns(owner.turns.GetUntracked())
	client, sourceFile := owner.engine, owner.File
	var sourceCommand *exec.Cmd
	if client != nil && client.cmd != nil {
		command := *client.cmd
		sourceCommand = &command
	}
	proof := &continuationRetainedSource{sessionID: s.ID, segmentID: segmentID, generation: live.generation}
	live.proofs = append(live.proofs, proof)
	request := continuationRequest{TurnID: "turn-" + rand.Text(), Text: text, Images: slices.Clone(images)}
	for i := range request.Images {
		request.Images[i].Data = slices.Clone(request.Images[i].Data)
	}
	s.continuationNext = nil
	s.readySig.Set(false)
	s.turns.Update(func(ts []turn) []turn {
		return append(ts, turn{ID: request.TurnID, Prompt: text, Images: images, Status: chat.Running, Start: a.cx.Now()})
	})
	s.runningSig.Set(true)
	s.status.Set(statusStarting)
	s.conversation.JumpToLatest()
	cwd, piPath, sessions := s.WS, a.piPath(), a.st.sessions
	settings := codexLaunchSettingsWithPreferences(s.codexLaunch, a.st.config().ACPChoices[codexNativeID].Values)
	go func() {
		defer close(done)
		defer cancel()
		if previous != nil {
			<-previous
		}
		err := a.runContinuationSwitch(ctx, s, client, sourceFile, sourceCommand, live, proof, manifest, choice, settings, cwd, piPath, sessions, request, initialHistory)
		a.cx.Post(func() {
			if a.byID[s.ID] != s || s.continuationLive != live || s.deleting {
				return
			}
			live.busy = false
			if err != nil {
				// A durable sending/accepted marker is never permission to
				// resend. Preserve the request and show the saved good history.
				s.continuationError = err
				a.failTurn(s, request.TurnID, err.Error())
				s.notice.Set(err.Error())
			} else {
				s.status.Set(statusIdle)
				s.runningSig.Set(false)
				s.loaded.Set(false)
				a.loadContinuationHistory(s)
			}
			a.bumpSessionUI(s)
		})
	}()
	return request.TurnID
}

func (a *app) continuationPublish(ctx context.Context, s *session, live *continuationLiveSession, fn func()) error {
	return continuationWait(ctx, a.lifetime.Done(), a.cx.Post, func() error {
		if ctx.Err() != nil || a.st != live.store || a.byID[s.ID] != s || s.continuationLive != live || s.deleting || s.agentStopping {
			return errContinuationSourceBusy
		}
		fn()
		return nil
	})
}

func (a *app) runContinuationSwitch(ctx context.Context, s *session, sourceClient *piClient, sourceFile string, sourceCommand *exec.Cmd, live *continuationLiveSession,
	proof *continuationRetainedSource, manifest sessionContinuation, choice continuationBackendChoice,
	settings codexLaunchSettings, cwd, piPath, sessions string, request continuationRequest, initialHistory []turn) (err error) {
	st := live.store
	if manifest.SessionID == "" {
		// Capture the committed application projection, not a moving native
		// branch. Late callbacks append separately to the retained segment.
		if sourceClient == nil || sourceCommand == nil {
			return errContinuationUnavailable
		}
		var native struct {
			SessionID   string `json:"sessionId"`
			SessionFile string `json:"sessionFile"`
		}
		if err := sourceClient.callReserved(ctx, map[string]any{"type": "get_state"}, &native, 10*time.Second, nil); err != nil {
			return err
		}
		if native.SessionFile == "" || native.SessionID == "" || !samePath(native.SessionFile, sourceFile) {
			return errContinuationConflict
		}
		scope, err := scopedContinuationPiPlan(sourceCommand, sessions, native.SessionID)
		if err != nil {
			return err
		}
		proof.binding = continuationNativeBinding{Driver: "pi", Profile: scope.selection.Profile, Cwd: scope.selection.Cwd,
			NativeSessionID: native.SessionID, NativePath: native.SessionFile}
		lease, err := st.acquireContinuationWriter(ctx, proof.sessionID, []continuationNativeBinding{proof.binding})
		if err != nil {
			return err
		}
		if err := a.continuationPublish(ctx, s, live, func() { live.lease = lease }); err != nil {
			_ = lease.Close()
			return err
		}
		manifest, _, err = st.adoptContinuationPiProjection(ctx, proof.sessionID, proof.segmentID, proof.binding, lease,
			func() error { return errors.Join(ctx.Err(), proof.check(proof.generation)) }, proof, initialHistory)
		if err != nil {
			return err
		}
	} else {
		for _, segment := range manifest.Segments {
			if segment.ID == proof.segmentID {
				proof.binding = segment.Binding
			}
		}
	}
	if err := a.continuationPublish(ctx, s, live, func() {
		a.publishContinuationManifest(s, manifest)
		for _, owner := range live.owners {
			a.saveContinuationTurns(owner)
		}
	}); err != nil {
		return err
	}
	var piPlan *continuationPiPlan
	var codexPlan *continuationCodexPlan
	var selection continuationBackendSelection
	if choice.backend == "pi" {
		piPlan, err = planContinuationPi(cwd, piPath, sessions)
		if err == nil {
			selection = piPlan.selection
		}
	} else {
		codexPlan, err = planContinuationCodex(cwd, choice.command, choice.args, choice.env, settings, acpHooks{})
		if err == nil {
			selection = codexPlan.selection
		}
	}
	if err != nil {
		return err
	}
	draft := continuationHandoff{Version: sessionContinuationVersion, SessionID: proof.sessionID,
		ID: "handoff-" + rand.Text(), SourceSegmentID: proof.segmentID, TargetSegmentID: "segment-" + rand.Text(),
		Generation: proof.generation, Target: selection, Phase: continuationPrepared, Request: request}
	c, source, err := st.prepareRetainedContinuation(ctx, manifest.Revision, draft, live.lease, proof,
		continuationContextBudget{HistoryBytes: continuationHistoryBudget})
	if err != nil {
		return err
	}
	if piPlan != nil {
		run, started, startErr := st.startContinuationPi(ctx, c.token(), live.lease, piPlan, source, proof.inspect)
		if run != nil {
			defer func() {
				if err != nil {
					_ = run.stop(context.Background())
				}
			}()
		}
		if startErr != nil {
			return startErr
		}
		if err = a.continuationPublish(ctx, s, live, func() {
			a.publishContinuationManifest(s, started.Manifest)
			s.engine, s.File, s.backend, s.acpPreset, s.acpSID = run.client, run.binding.NativePath, "", "", ""
			generation := s.piGeneration.Add(1)
			run.client.setHooks(hooks{onEvent: func(ev piEvent) { a.onPiEventGeneration(s, generation, ev) },
				onUI:   func(req uiRequest) { a.onPiUIGeneration(s, generation, req) },
				onExit: func(err error) { a.onPiExit(s, generation, err) }})
		}); err != nil {
			return err
		}
		c, err = run.send(ctx, started.token(), proof.inspect)
		if err == nil {
			c, err = run.complete(ctx, c.token())
		}
		if err == nil {
			err = run.promote(c)
		}
	} else {
		run, started, startErr := st.startContinuationCodex(ctx, c.token(), live.lease, codexPlan, source, proof.inspect)
		if run != nil {
			defer func() {
				if err != nil {
					_ = run.stop(context.Background())
				}
			}()
		}
		if startErr != nil {
			return startErr
		}
		if err = a.continuationPublish(ctx, s, live, func() {
			a.publishContinuationManifest(s, started.Manifest)
			s.acp, s.acpSID, s.File, s.backend, s.acpPreset = run.client, run.binding.NativeSessionID, run.binding.NativePath, "acp", codexNativeID
			s.acpGeneration++
			s.acpTurnID = request.TurnID
			run.client.setHooks(a.continuationACPHooks(s, s.acpGeneration))
		}); err != nil {
			return err
		}
		c, _, err = run.send(ctx, started.token(), proof.inspect)
	}
	if err != nil {
		return err
	}
	return a.continuationPublish(ctx, s, live, func() {
		a.publishContinuationManifest(s, c.Manifest)
		s.acpTurnID = ""
		s.readySig.Set(true)
		s.agentClosed = false
		s.continuationSaved = make(map[string]bool)
		for _, t := range s.turns.GetUntracked() {
			s.continuationSaved[t.ID] = true
		}
	})
}
