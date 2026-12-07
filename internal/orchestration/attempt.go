//go:build !js && !android && !ios

package orchestration

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// AttemptIdentity binds callbacks to one admitted execution. A task revision is
// not an execution fence: a stale worker can observe a newer task revision.
type AttemptIdentity struct {
	SchemaVersion string `json:"schemaVersion"`
	ID            string `json:"id"`
	Number        int64  `json:"number"`
	Fence         int64  `json:"fence"`
}

func newAttemptIdentity() (*AttemptIdentity, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	return &AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: hex.EncodeToString(id[:]), Number: 1, Fence: 1}, nil
}

func attemptIdentity(t Task) AttemptIdentity {
	if t.Attempt == nil {
		return AttemptIdentity{}
	}
	return *t.Attempt
}

func (a AttemptIdentity) Valid() bool {
	id, err := hex.DecodeString(a.ID)
	return a.SchemaVersion == "attempt_identity.v1" && err == nil && len(id) == 16 && a.Number > 0 && a.Fence > 0
}

type AttemptRecord struct {
	AdmittedAt *time.Time `json:"admittedAt,omitempty"`
	Task       Task       `json:"task"`
}

type execution struct {
	attempt AttemptIdentity
	cancel  func()
}
