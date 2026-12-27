package transcript

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
)

// VolumeTransaction makes the current JSONL projection available for one
// operation. Implementations hydrate the projection before apply and publish
// a successful write only after apply returns nil.
//
// The callback is deliberately host-owned. It keeps the stable JSONL codec and
// Recorder invariants in this package while allowing an installed storage
// provider to own the backing volume.
type VolumeTransaction func(ctx context.Context, directory string, write bool, apply func() error) error

// NewTransactionalRecorder exposes a normal Recorder while serializing its
// file-backed Journal operations through a provider-owned volume transaction.
// dir remains the caller-visible session directory. volumeDir is private to
// the storage provider and is the only directory touched by the native JSONL
// recorder.
func NewTransactionalRecorder(
	sessionID string,
	dir string,
	volumeDir string,
	transact VolumeTransaction,
) (*Recorder, error) {
	if !filepath.IsLocal(sessionID) || sessionID == "." || filepath.Base(sessionID) != sessionID || strings.ContainsAny(sessionID, "/\\:\x00") {
		return nil, errors.New("transactional recorder requires a valid session ID")
	}
	if dir == "" || volumeDir == "" {
		return nil, errors.New("transactional recorder requires logical and volume directories")
	}
	if transact == nil {
		return nil, errors.New("transactional recorder requires a volume transaction")
	}
	journal := &transactionalJournal{
		native:     NewSyncRecorder(sessionID, volumeDir),
		logicalDir: dir,
		volumeDir:  volumeDir,
		transact:   transact,
	}
	return NewRecorderWithJournal(sessionID, dir, journal)
}

type transactionalJournal struct {
	mu         sync.Mutex
	native     *Recorder
	logicalDir string
	volumeDir  string
	transact   VolumeTransaction
	poisoned   error
}

var _ Journal = (*transactionalJournal)(nil)

// Branches can temporarily operate on two Recorder instances. This gate
// establishes one lock order before their per-recorder locks are acquired.
var transactionalBranchMu sync.Mutex

func (j *transactionalJournal) Path() string { return j.native.Path() }

func (j *transactionalJournal) LastHistoryWrite() (string, bool) {
	return j.native.LastHistoryWrite()
}

func (j *transactionalJournal) run(ctx context.Context, write bool, apply func() error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.runLocked(ctx, write, apply)
}

func (j *transactionalJournal) runLocked(ctx context.Context, write bool, apply func() error) error {
	if j.poisoned != nil {
		return fmt.Errorf("transactional recorder is unavailable after uncertain write: %w", j.poisoned)
	}

	var advanced bool
	err := j.transact(ctx, j.volumeDir, write, func() error {
		applyErr := apply()
		advanced = applyErr == nil || IsDurabilityUncertain(applyErr)
		// A projection may be atomically replaced by the provider before the
		// next transaction. Never retain an old descriptor between calls.
		closeErr := j.native.Close()
		if applyErr != nil {
			return applyErr
		}
		return closeErr
	})
	if err != nil && write && advanced {
		j.poisoned = err
	}
	return err
}

func (j *transactionalJournal) read(apply func() error) error {
	return j.run(context.Background(), false, apply)
}

func (j *transactionalJournal) write(apply func() error) error {
	return j.run(context.Background(), true, apply)
}

func (j *transactionalJournal) Stat() (info os.FileInfo, err error) {
	err = j.read(func() error { info, err = j.native.Stat(); return err })
	return info, err
}

func (j *transactionalJournal) Reserve() error { return j.write(j.native.Reserve) }
func (j *transactionalJournal) Remove() error  { return j.write(j.native.Remove) }

// Each write closes its descriptor and waits for the provider commit. There
// is no pending buffered work once the journal lock is acquired.
func (j *transactionalJournal) Flush() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.poisoned
}
func (j *transactionalJournal) Close() error { return j.Flush() }
func (j *transactionalJournal) ConfirmPublication() error {
	return j.write(j.native.ConfirmPublication)
}

func (j *transactionalJournal) LoadFullContext(ctx context.Context) (result *LoadResult, err error) {
	err = j.run(ctx, false, func() error { result, err = j.native.LoadFullContext(ctx); return err })
	return result, err
}

func (j *transactionalJournal) LoadRefProjection() (result *LoadResult, err error) {
	err = j.read(func() error { result, err = j.native.LoadRefProjection(); return err })
	return result, err
}

func (j *transactionalJournal) RuntimeItemDeliveryCoverage(ids []string) (covered map[string]struct{}, err error) {
	err = j.read(func() error { covered, err = j.native.RuntimeItemDeliveryCoverage(ids); return err })
	return covered, err
}

func (j *transactionalJournal) Record(messages []*schema.Message, isAssistant bool) error {
	return j.write(func() error { return j.native.Record(messages, isAssistant) })
}

func (j *transactionalJournal) RecordMessages(messages []*schema.Message) error {
	return j.write(func() error { return j.native.RecordMessages(messages) })
}

func (j *transactionalJournal) RecordRuntimeUserPrompt(record PromptRecord, message *schema.Message, runtimeItemID string) error {
	return j.write(func() error { return j.native.RecordRuntimeUserPrompt(record, message, runtimeItemID) })
}

func (j *transactionalJournal) RecordUserPrompt(record PromptRecord, message *schema.Message) error {
	return j.write(func() error { return j.native.RecordUserPrompt(record, message) })
}

func (j *transactionalJournal) RecordMetadata(key, value string) error {
	return j.write(func() error { return j.native.RecordMetadata(key, value) })
}

func (j *transactionalJournal) CommitMetadataAtRevision(expected TranscriptRevision, entry *MetadataEntry) error {
	return j.write(func() error { return j.native.CommitMetadataAtRevision(expected, entry) })
}

func (j *transactionalJournal) RecordAuxiliaryUsage(usage UsageSummary) error {
	return j.write(func() error { return j.native.RecordAuxiliaryUsage(usage) })
}

func (j *transactionalJournal) RecordGoalUsage(record GoalUsageRecord) error {
	return j.write(func() error { return j.native.RecordGoalUsage(record) })
}

func (j *transactionalJournal) RecordContentReplacements(replacements []Replacement) error {
	return j.write(func() error { return j.native.RecordContentReplacements(replacements) })
}

func (j *transactionalJournal) RecordFileHistorySnapshot(files map[string]FileState) error {
	return j.write(func() error { return j.native.RecordFileHistorySnapshot(files) })
}

func (j *transactionalJournal) RecordLifecycleBoundaryWithUsage(kind LifecycleBoundaryKind, messages []*schema.Message, replacements []Replacement, fileStates map[string]FileState, usage UsageSummary, usageKnown bool) error {
	return j.write(func() error {
		return j.native.RecordLifecycleBoundaryWithUsage(kind, messages, replacements, fileStates, usage, usageKnown)
	})
}

func (j *transactionalJournal) ReplaceWithReplacements(messages []*schema.Message, replacements []Replacement) error {
	return j.write(func() error { return j.native.ReplaceWithReplacements(messages, replacements) })
}

func (j *transactionalJournal) AtomicReplace(messages []*schema.Message) error {
	return j.write(func() error { return j.native.AtomicReplace(messages) })
}

func (j *transactionalJournal) BranchProjectionWithState(newSessionID string, messages []BranchMessage, state BranchState) (branched *Recorder, err error) {
	branched, err = NewTransactionalRecorder(newSessionID, j.logicalDir, j.volumeDir, j.transact)
	if err != nil {
		return nil, err
	}
	return j.BranchProjectionToWithState(branched, messages, state)
}

func (j *transactionalJournal) BranchProjectionToWithState(target *Recorder, messages []BranchMessage, state BranchState) (branched *Recorder, err error) {
	if target == nil {
		return nil, errors.New("branch target recorder is nil")
	}
	targetJournal, ok := target.journal.(*transactionalJournal)
	if !ok || targetJournal.transact == nil || targetJournal.volumeDir != j.volumeDir {
		return nil, errors.New("branch target recorder does not share the source volume")
	}
	transactionalBranchMu.Lock()
	defer transactionalBranchMu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	if targetJournal != j {
		targetJournal.mu.Lock()
		defer targetJournal.mu.Unlock()
	}
	if targetJournal.poisoned != nil {
		return nil, targetJournal.poisoned
	}
	err = j.runLocked(context.Background(), true, func() error {
		_, err = j.native.BranchProjectionToWithState(targetJournal.native, messages, state)
		return errors.Join(err, targetJournal.native.Close())
	})
	if err != nil {
		if j.poisoned != nil {
			targetJournal.poisoned = j.poisoned
		}
		return nil, err
	}
	return target, nil
}

// The remaining methods only access Recorder-owned in-memory identity maps.
// They intentionally avoid a volume transaction.
func (j *transactionalJournal) LatestMessageEntryIdentity(message *schema.Message) (MessageEntryIdentity, bool) {
	return j.native.LatestMessageEntryIdentity(message)
}

func (j *transactionalJournal) PromptRecordBindings(messages []*schema.Message) []PromptRecordBinding {
	return j.native.PromptRecordBindings(messages)
}

func (j *transactionalJournal) RebindPromptRecords(source, target []*schema.Message) error {
	return j.native.RebindPromptRecords(source, target)
}

func (j *transactionalJournal) StageAssistantOrigin(message *schema.Message, origin AssistantOrigin) error {
	return j.native.StageAssistantOrigin(message, origin)
}

func (j *transactionalJournal) AssistantOrigin(message *schema.Message) (AssistantOrigin, bool) {
	return j.native.AssistantOrigin(message)
}

func (j *transactionalJournal) AssistantOriginResolver() OriginResolver {
	return j.native.AssistantOriginResolver()
}

func (j *transactionalJournal) RebindAssistantOrigins(source, target []*schema.Message) error {
	return j.native.RebindAssistantOrigins(source, target)
}
