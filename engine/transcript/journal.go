package transcript

import (
	"context"
	"errors"
	"os"

	"github.com/abietic/yhc/engine/internal/promptrecord"
	"github.com/abietic/yhc/engine/internal/providerorigin"
	"github.com/cloudwego/eino/schema"
)

// Public aliases let host-provided journals implement rich prompt and origin bindings.
type (
	PromptRecord     = promptrecord.Record
	AssistantOrigin  = providerorigin.Origin
	OriginResolver   = providerorigin.BindingResolver
	OriginResolution = providerorigin.BindingResolution
)

const (
	OriginAbsent           = providerorigin.BindingAbsent
	OriginLegacyUnverified = providerorigin.BindingLegacyUnverified
	OriginRecoveryMismatch = providerorigin.BindingRecoveryMismatch
	OriginVerified         = providerorigin.BindingVerified
)

// Journal supplies the durable operations for one session. Implementations own
// synchronization, stable record identities and publication acknowledgement.
// Path is the local session locator used to associate independent sidecars.
type Journal interface {
	Path() string
	Stat() (os.FileInfo, error)
	Reserve() error
	Remove() error
	Flush() error
	Close() error
	ConfirmPublication() error

	LoadFullContext(ctx context.Context) (*LoadResult, error)
	LoadRefProjection() (*LoadResult, error)
	RuntimeItemDeliveryCoverage(
		ids []string,
	) (map[string]struct{}, error)

	Record(messages []*schema.Message, isAssistant bool) error
	RecordMessages(messages []*schema.Message) error
	RecordRuntimeUserPrompt(
		record PromptRecord,
		message *schema.Message,
		runtimeItemID string,
	) error
	RecordUserPrompt(
		record PromptRecord,
		message *schema.Message,
	) error
	RecordMetadata(key, value string) error
	RecordAuxiliaryUsage(usage UsageSummary) error
	RecordGoalUsage(record GoalUsageRecord) error
	RecordContentReplacements(replacements []Replacement) error
	RecordFileHistorySnapshot(files map[string]FileState) error
	RecordLifecycleBoundaryWithUsage(
		kind LifecycleBoundaryKind,
		messages []*schema.Message,
		replacements []Replacement,
		fileStates map[string]FileState,
		usage UsageSummary,
		usageKnown bool,
	) error

	ReplaceWithReplacements(messages []*schema.Message, replacements []Replacement) error
	AtomicReplace(messages []*schema.Message) error
	BranchProjectionWithState(
		newSessionID string,
		messages []BranchMessage,
		state BranchState,
	) (*Recorder, error)
	BranchProjectionToWithState(
		target *Recorder,
		messages []BranchMessage,
		state BranchState,
	) (*Recorder, error)

	LatestMessageEntryIdentity(message *schema.Message) (MessageEntryIdentity, bool)
	PromptRecordBindings(
		messages []*schema.Message,
	) []PromptRecordBinding
	RebindPromptRecords(
		source []*schema.Message,
		target []*schema.Message,
	) error
	StageAssistantOrigin(
		message *schema.Message,
		origin AssistantOrigin,
	) error
	AssistantOrigin(
		message *schema.Message,
	) (AssistantOrigin, bool)
	AssistantOriginResolver() OriginResolver
	RebindAssistantOrigins(
		source []*schema.Message,
		target []*schema.Message,
	) error
}

var _ Journal = (*Recorder)(nil)

// NewRecorderWithJournal binds a storage implementation to the public session
// identity while preserving the Recorder API used by existing engine clients.
func NewRecorderWithJournal(sessionID, dir string, journal Journal) (*Recorder, error) {
	if journal == nil {
		return nil, errors.New("session journal is required")
	}
	return &Recorder{SessionID: sessionID, Dir: dir, journal: journal}, nil
}

// Stat returns the session object owned by this handle. It preserves os.ErrNotExist.
func (r *Recorder) Stat() (os.FileInfo, error) {
	if r != nil && r.journal != nil {
		return r.journal.Stat()
	}
	return os.Stat(r.Path())
}

// Reserve atomically claims a new transcript object before execution starts.
func (r *Recorder) Reserve() error {
	if r == nil {
		return errors.New("transcript recorder is nil")
	}
	if r.journal != nil {
		return r.journal.Reserve()
	}
	path := r.Path()
	if path == "" {
		return errors.New("session transcript path is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	release, err := r.lockRewriteLocked()
	if err != nil {
		return err
	}
	defer release()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	r.parentDirSyncPending = true
	if r.writer != nil {
		r.writerEnd = 0
	}
	return nil
}

// Remove releases the durable object owned by this handle.
func (r *Recorder) Remove() error {
	if r != nil && r.journal != nil {
		return r.journal.Remove()
	}
	if r.Path() == "" {
		return errors.New("session transcript path is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	unlock, err := r.lockRewriteLocked()
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(r.Path()); err != nil {
		return err
	}
	r.writerEnd = -1
	return nil
}
