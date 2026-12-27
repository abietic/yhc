package engine

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/abietic/yhc/engine/internal/filelease"
)

var errRuntimeInputChanged = errors.New("another writer owns or changed the runtime input ledger. Reopen the session before continuing")

// A second transport may have restored the old approval before the first
// process dispatched it. Every writer, including ordinary enqueue and recovery,
// must compare under the same lease or it could resurrect that approval.
func (c *RuntimeInputCoordinator) replaceLedgerLocked(tempPath string) error {
	release, err := c.borrowLedgerLeaseLocked()
	if err != nil {
		return err
	}
	defer release()
	if err := os.Rename(tempPath, c.path); err != nil {
		return fmt.Errorf("runtime input coordinator: replace ledger: %w", err)
	}
	return nil
}

// A Goal query or restore may already own the lease. Nested writes must
// still verify the digest, but must never unlock the outer transaction.
// Both borrow and release run under c.mu.
func (c *RuntimeInputCoordinator) borrowLedgerLeaseLocked() (func(), error) {
	if c.ledgerLease != nil {
		if err := c.checkLedgerLocked(); err != nil {
			return nil, err
		}
		return func() {}, nil
	}
	if err := c.acquireLedgerLeaseLocked(); err != nil {
		return nil, err
	}
	return c.releaseLedgerLeaseLocked, nil
}

// While recorded results are visible on disk, an in-flight model request
// still owns the turn. Reuse the same lease for its own queue writes. Process
// exit releases the lease without giving another reader a stale claim.
func (c *RuntimeInputCoordinator) acquireLedgerLeaseLocked() error {
	err := c.tryLedgerLeaseLocked()
	if errors.Is(err, filelease.ErrBusy) {
		c.stale.Store(true)
		return errRuntimeInputChanged
	}
	return err
}

// A staged restore can retry a busy lease before it publishes any state.
// The digest comparison still rejects an actual change on the next attempt.
func (c *RuntimeInputCoordinator) tryLedgerLeaseLocked() error {
	if c.stale.Load() || c.ledgerLease != nil {
		return errRuntimeInputChanged
	}
	lock, err := filelease.TryEmpty(c.path + ".lock")
	if err != nil {
		return fmt.Errorf("lock runtime input ledger: %w", err)
	}
	c.ledgerLease = lock
	if err := c.checkLedgerLocked(); err != nil {
		c.releaseLedgerLeaseLocked()
		return err
	}
	return nil
}

func (c *RuntimeInputCoordinator) releaseLedgerLeaseLocked() {
	if c.ledgerLease != nil {
		c.ledgerLease.Close()
		c.ledgerLease = nil
	}
}

// An idle reader may never attempt a claim and thus never learn that a
// different process completed the turn. Fence its optional Close write too.
// Transfer the lease to the caller instead of holding c.mu while sampling
// the session, which would invert the session -> coordinator lock order.
func (c *RuntimeInputCoordinator) takeClosingLease() (*filelease.EmptyLock, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" {
		return nil, nil
	}
	// A missing ledger is itself a revision. An older reader cannot skip
	// the lease while another process creates the first decision.
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return nil, err
	}
	if err := c.acquireLedgerLeaseLocked(); err != nil {
		return nil, err
	}
	lock := c.ledgerLease
	c.ledgerLease = nil
	return lock, nil
}

func (c *RuntimeInputCoordinator) checkLedgerLocked() error {
	if !c.ledgerLease.ValidFor(c.path + ".lock") {
		c.stale.Store(true)
		return errRuntimeInputChanged
	}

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
	return nil
}

func runtimeInputDigest(data []byte) [sha256.Size]byte {
	if data == nil {
		return [sha256.Size]byte{}
	}
	return sha256.Sum256(data)
}
