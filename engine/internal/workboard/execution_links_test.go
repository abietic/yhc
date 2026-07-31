package workboard

import (
	"errors"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

func TestExecutionLinkUpgradeRepairsPreparedMarkerLastState(t *testing.T) {
	dir := authorityPrivateTempDir(t)
	record := validAuthorityRecordFixture()
	store, err := NewStore(StoreConfig{Dir: dir, SessionID: record.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Cutover(record, backupFromRecord(record)); err != nil {
		t.Fatal(err)
	}
	next := cloneAuthorityRecord(record)
	next.Version = AuthorityRecordVersionV3
	next.Board.Revision++
	next.ExecutionLinks = []ExecutionLink{testExecutionLink(record, "task:1", 1)}
	store.config.Failure = func(stage StoreStage) error {
		if stage == StoreStageMarkerEncode {
			return errors.New("stop before marker")
		}
		return nil
	}
	if _, err := store.UpgradeExecutionLinks(record.BoardID, record.Board.Revision, next); err == nil {
		t.Fatal("expected prepared upgrade failure")
	}
	store.config.Failure = nil
	state, err := store.Inspect()
	if err != nil {
		t.Fatalf("repair prepared upgrade: %v", err)
	}
	if state.Record.Version != AuthorityRecordVersionV3 || len(state.Record.ExecutionLinks) != 1 {
		t.Fatalf("repaired record = %+v", state.Record)
	}
	artifacts, err := store.artifacts(false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := artifacts.Read(ArtifactMarker)
	if err != nil {
		t.Fatal(err)
	}
	marker, err := DecodeAuthorityMarker(data, record.SessionID)
	if err != nil || marker.Version != AuthorityMarkerVersionV2 || marker.MinimumReader != MinimumReaderV3 {
		t.Fatalf("repaired marker = %+v, %v", marker, err)
	}
}

func TestExecutionLinkUpgradeFailureInventoryConverges(t *testing.T) {
	fileStages := []FailureStage{
		FailureCreate,
		FailureChmod,
		FailureWrite,
		FailureSync,
		FailureClose,
		FailureRename,
		FailureDirSync,
	}
	for _, kind := range []ArtifactKind{
		ArtifactAuthority,
		ArtifactMarker,
	} {
		for _, stage := range fileStages {
			t.Run(string(kind)+"/"+string(stage), func(t *testing.T) {
				dir := authorityPrivateTempDir(t)
				record := validAuthorityRecordFixture()
				store, err := NewStore(StoreConfig{
					Dir: dir, SessionID: record.SessionID,
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := store.Cutover(
					record,
					backupFromRecord(record),
				); err != nil {
					t.Fatal(err)
				}
				inject := true
				store.config.FileFailure = func(
					currentKind ArtifactKind,
					currentStage FailureStage,
				) error {
					if inject &&
						currentKind == kind &&
						currentStage == stage {
						inject = false
						return errors.New("stop")
					}
					return nil
				}
				next := executionLinkUpgradeFixture(record)
				if _, err := store.UpgradeExecutionLinks(
					record.BoardID,
					record.Board.Revision,
					next,
				); err == nil {
					t.Fatal("expected upgrade write failure")
				}
				state, err := store.Inspect()
				if err != nil {
					t.Fatalf("inspect failed upgrade: %v", err)
				}
				wantVersion := AuthorityRecordVersion
				wantLinks := 0
				if kind == ArtifactMarker {
					wantVersion = AuthorityRecordVersionV3
					wantLinks = 1
				}
				if state.Record.Version != wantVersion ||
					len(state.Record.ExecutionLinks) != wantLinks {
					t.Fatalf(
						"converged record = version %d links %d",
						state.Record.Version,
						len(state.Record.ExecutionLinks),
					)
				}
				assertNoArtifactTemps(t, dir)
			})
		}
	}

	for _, stage := range []StoreStage{
		StoreStageAuthorityEncode,
		StoreStageMarkerEncode,
		StoreStageMarkerReread,
	} {
		t.Run(string(stage), func(t *testing.T) {
			dir := authorityPrivateTempDir(t)
			record := validAuthorityRecordFixture()
			inject := true
			store, err := NewStore(StoreConfig{
				Dir: dir, SessionID: record.SessionID,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Cutover(
				record,
				backupFromRecord(record),
			); err != nil {
				t.Fatal(err)
			}
			store.config.Failure = func(current StoreStage) error {
				if inject && current == stage {
					inject = false
					return errors.New("stop")
				}
				return nil
			}
			if _, err := store.UpgradeExecutionLinks(
				record.BoardID,
				record.Board.Revision,
				executionLinkUpgradeFixture(record),
			); err == nil {
				t.Fatal("expected upgrade stage failure")
			}
			state, err := store.Inspect()
			if err != nil {
				t.Fatalf("inspect failed upgrade: %v", err)
			}
			wantVersion := AuthorityRecordVersionV3
			wantLinks := 1
			if stage == StoreStageAuthorityEncode {
				wantVersion = AuthorityRecordVersion
				wantLinks = 0
			}
			if state.Record.Version != wantVersion ||
				len(state.Record.ExecutionLinks) != wantLinks {
				t.Fatalf(
					"converged record = version %d links %d",
					state.Record.Version,
					len(state.Record.ExecutionLinks),
				)
			}
		})
	}
}

func TestAdapterExecutionLinkAdmissionAndTerminalSettlementGuard(t *testing.T) {
	dir := authorityPrivateTempDir(t)
	manager := tools.NewTaskManager()
	first := manager.Create("task", "description", "", nil)
	adapter, err := BindLogicalWorkAdapter(AdapterConfig{
		SessionID: "session", Dir: dir, LeaderScope: tools.TodoScope{SessionID: "session"},
		Clock: fixedAdapterClock(), NewBoardID: func() string { return "board" },
	}, manager)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.CreateWithError("cutover", "", "", nil); err != nil {
		t.Fatal(err)
	}
	item := taskItemByLegacyID(t, adapter.record.Board, first.ID)
	request := AdmitExecutionLinkRequest{BoardID: adapter.record.BoardID, BoardRevision: adapter.record.Board.Revision, WorkItemID: item.ID, WorkItemRevision: item.Revision, AgentID: "child", Generation: 1, ParentSessionID: "session", ParentThreadID: "thread", ParentAgentID: "parent", ParentToolUseID: "tool", AdmittedAt: time.Date(2026, 7, 31, 1, 0, 0, 0, time.UTC)}
	if err := adapter.AdmitExecutionLink(request); err != nil {
		t.Fatalf("admit link: %v", err)
	}
	if adapter.record.Version != AuthorityRecordVersionV3 || len(adapter.record.ExecutionLinks) != 1 {
		t.Fatalf("admitted record = %+v", adapter.record)
	}
	if err := adapter.AdmitExecutionLink(request); err != nil {
		t.Fatalf("idempotent admission: %v", err)
	}
	request.WorkItemID = "task:2"
	if err := adapter.AdmitExecutionLink(request); err == nil {
		t.Fatal("expected conflicting key rejection")
	}
	completed := tools.TaskStatusCompleted
	if _, _, err := manager.Update(tools.TaskUpdate{TaskID: first.ID, Status: &completed}); err == nil {
		t.Fatal("expected missing settlement callback rejection")
	}
	adapter.config.SettlementSnapshot = func(keys []ExecutionSettlementKey) ([]ExecutionSettlement, error) {
		return []ExecutionSettlement{{Key: keys[0], Settled: true}}, nil
	}
	if _, _, err := manager.Update(tools.TaskUpdate{TaskID: first.ID, Status: &completed}); err != nil {
		t.Fatalf("settled completion: %v", err)
	}
}

func TestExecutionLinksRejectDestructiveRecoveryAndDoNotFork(t *testing.T) {
	dir := authorityPrivateTempDir(t)
	manager := tools.NewTaskManager()
	first := manager.Create("task", "description", "", nil)
	adapter, err := BindLogicalWorkAdapter(AdapterConfig{
		SessionID: "source",
		Dir:       dir,
		LeaderScope: tools.TodoScope{
			SessionID: "source",
		},
		Clock:      fixedAdapterClock(),
		NewBoardID: func() string { return "source-board" },
	}, manager)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.CreateWithError("cutover", "", "", nil); err != nil {
		t.Fatal(err)
	}
	item := taskItemByLegacyID(t, adapter.record.Board, first.ID)
	if err := adapter.AdmitExecutionLink(AdmitExecutionLinkRequest{
		BoardID:          adapter.record.BoardID,
		BoardRevision:    adapter.record.Board.Revision,
		WorkItemID:       item.ID,
		WorkItemRevision: item.Revision,
		AgentID:          "child",
		Generation:       1,
		ParentSessionID:  "source",
		ParentThreadID:   "thread",
		ParentToolUseID:  "tool",
		AdmittedAt: time.Date(
			2026, 7, 31, 1, 0, 0, 0, time.UTC,
		),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Recover(RecoveryRequest{
		SessionID:           "source",
		BoardID:             adapter.record.BoardID,
		Revision:            adapter.record.Board.Revision,
		AcknowledgeDataLoss: true,
	}); err == nil {
		t.Fatal("linked destructive recovery succeeded")
	}

	adapter.config.NewBoardID = func() string { return "child-board" }
	fork, err := adapter.PrepareFork("source", "child-session", dir)
	if err != nil {
		t.Fatalf("prepare fork: %v", err)
	}
	if fork.Record.Version != AuthorityRecordVersion ||
		len(fork.Record.ExecutionLinks) != 0 {
		t.Fatalf("fork copied execution relations: %+v", fork.Record)
	}
}

func TestExecutionLinkValidationRetainsFieldAndReaderFloorLimits(t *testing.T) {
	record := validAuthorityRecordFixture()
	record.Version = AuthorityRecordVersionV3
	record.ExecutionLinks = []ExecutionLink{
		testExecutionLink(record, "task:1", 1),
	}
	record.ExecutionLinks[0].AgentID = string(
		make([]byte, MaxFieldBytes+1),
	)
	if _, err := EncodeAuthorityRecord(record); err == nil {
		t.Fatal("oversized execution-link field encoded")
	}

	dir := authorityPrivateTempDir(t)
	store, err := NewStore(StoreConfig{
		Dir: dir, SessionID: record.SessionID,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := validAuthorityRecordFixture()
	if _, err := store.Cutover(base, backupFromRecord(base)); err != nil {
		t.Fatal(err)
	}
	artifacts, err := store.artifacts(false)
	if err != nil {
		t.Fatal(err)
	}
	marker, err := EncodeAuthorityMarker(AuthorityMarker{
		Version:       AuthorityMarkerVersionV2,
		SessionID:     base.SessionID,
		MinimumReader: MinimumReaderV3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := artifacts.Write(ArtifactMarker, marker); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Inspect(); err == nil {
		t.Fatal("marker-v2/record-v2 pairing was accepted")
	}
}

func testExecutionLink(record AuthorityRecord, itemID string, revision uint64) ExecutionLink {
	return ExecutionLink{BoardID: record.BoardID, WorkItemID: itemID, WorkItemRevision: revision, AgentID: "child", Generation: 1, Actor: "agent_launch_admission", ParentSessionID: record.SessionID, ParentThreadID: "thread", ParentAgentID: "parent", ParentToolUseID: "tool", AdmittedAt: time.Date(2026, 7, 31, 1, 0, 0, 0, time.UTC)}
}

func executionLinkUpgradeFixture(record AuthorityRecord) AuthorityRecord {
	next := cloneAuthorityRecord(record)
	next.Version = AuthorityRecordVersionV3
	next.Board.Revision++
	next.ExecutionLinks = []ExecutionLink{
		testExecutionLink(record, "task:1", 1),
	}
	return next
}
