package engine

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/abietic/yhc/engine/internal/filelease"
)

var errRuntimeInputChanged = errors.New("another writer owns or changed the runtime input ledger. Reopen the session before continuing")

// A second transport may have restored the old approval before the first
// process dispatched it. Every writer, including ordinary enqueue and recovery,
// must compare under the same lease or it could resurrect that approval.
func (c *RuntimeInputCoordinator) replaceLedgerLocked(tempPath string) error {
	lock, err := filelease.TryEmpty(c.path + ".lock")
	if errors.Is(err, filelease.ErrBusy) {
		c.stale.Store(true)
		return errRuntimeInputChanged
	}
	if err != nil {
		return fmt.Errorf("lock runtime input ledger: %w", err)
	}
	defer lock.Close()

	// Compare the exact snapshot (including its revision) without decoding
	// large queued prompts or retaining their contents after the commit.
	data, err := readRuntimeInputLedger(c.path)
	if err != nil {
		return err
	}
	if runtimeInputDigest(data) != c.ledgerDigest {
		c.stale.Store(true)
		current, err := decodeRuntimeInputEnvelope(data)
		if err != nil {
			return err
		}
		for _, item := range current.Items {
			if graphDecisionNeedsReview(item) {
				return graphDecisionReviewError(item)
			}
		}
		return errRuntimeInputChanged
	}
	if err := os.Rename(tempPath, c.path); err != nil {
		return fmt.Errorf("runtime input coordinator: replace ledger: %w", err)
	}
	return nil
}

func runtimeInputDigest(data []byte) [sha256.Size]byte {
	if data == nil {
		return [sha256.Size]byte{}
	}
	return sha256.Sum256(data)
}
