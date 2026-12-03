package plugins

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

const (
	// Two independent sessions keep the 10k history tier representative without
	// turning the one-iteration comparison into a multi-minute fixture build per
	// extra session.
	benchmarkHistorySessions       = 2
	benchmarkHistoryPageSize       = 25
	benchmarkAppendMessageContents = "bounded storage benchmark append payload"
)

type storageBenchmarkBackend struct {
	name    string
	profile *RuntimeProfile
}

type storageBenchmarkFixture struct {
	store        session.Storage
	root         string
	sessionID    string
	pagePath     string
	messageCount int
	sessionInfo  session.SessionInfo
}

// BenchmarkSessionStorageHistory compares the production JSONL storage provider
// with the selected SQLite storage package. Setup and correctness checks are kept
// outside each timed operation. The append benchmark writes exactly b.N messages
// to one pre-created session, so its growth is bounded by the benchmark runner.
//
// Set YHC_STORAGE_TEST_PACKAGE to benchmark a different installed storage package.
// It must be a package directory containing plugin.json with a session-storage
// provider compatible with the SQLite package contract.
func BenchmarkSessionStorageHistory(b *testing.B) {
	for _, backend := range storageBenchmarkBackends(b) {
		for _, messageCount := range []int{100, 10_000} {
			prefix := backend.name + "/messages=" + strconv.Itoa(messageCount) + "/"
			for _, op := range []struct {
				name string
				run  func(*testing.B, storageBenchmarkFixture)
			}{{"append", benchmarkStorageAppend}, {"list-sessions", benchmarkStorageList}, {"message-page", benchmarkStoragePage}} {
				b.Run(prefix+op.name, func(b *testing.B) {
					op.run(b, prepareStorageBenchmarkFixture(b, backend, messageCount))
				})
			}
		}
	}
}

func storageBenchmarkBackends(b *testing.B) []storageBenchmarkBackend {
	b.Helper()
	return []storageBenchmarkBackend{
		{name: "jsonl"},
		{name: "installed", profile: conformanceProfile(b, storageConformancePackage(b))},
	}
}

func prepareStorageBenchmarkFixture(b *testing.B, backend storageBenchmarkBackend, messageCount int) storageBenchmarkFixture {
	b.Helper()
	root := b.TempDir()
	store := backend.profile.StorageProvider()
	paths := make([]string, 0, benchmarkHistorySessions)

	for sessionIndex := 0; sessionIndex < benchmarkHistorySessions; sessionIndex++ {
		sessionID := fmt.Sprintf("benchmark-history-%02d", sessionIndex)
		recorder, err := store.OpenRecorder(sessionID, root)
		if err != nil {
			b.Fatalf("open recorder for %s: %v", sessionID, err)
		}
		messages := make([]*schema.Message, 0, messageCount)
		for messageIndex := 0; messageIndex < messageCount; messageIndex++ {
			contents := fmt.Sprintf("history %s message %06d", sessionID, messageIndex)
			messages = append(messages, schema.UserMessage(contents))
		}
		if err := recorder.RecordMessages(messages); err != nil {
			b.Fatalf("record %d history messages for %s: %v", messageCount, sessionID, err)
		}
		now := time.Now().UTC()
		if err := session.WriteSessionMetadata(recorder, &session.SessionMetadataFull{
			SessionID:    sessionID,
			CWD:          root,
			CreatedAt:    now,
			UpdatedAt:    now,
			MessageCount: messageCount,
			IsLeaf:       true,
		}); err != nil {
			b.Fatalf("write metadata for %s: %v", sessionID, err)
		}
		if err := recorder.Close(); err != nil {
			b.Fatalf("close recorder for %s: %v", sessionID, err)
		}
		paths = append(paths, recorder.Path())
	}

	page := loadStorageBenchmarkPage(b, store, paths[0])
	if len(page.Entries) != benchmarkHistoryPageSize {
		b.Fatalf("prepared page has %d messages, want %d", len(page.Entries), benchmarkHistoryPageSize)
	}
	if page.Entries[0].Message == nil || !strings.HasPrefix(page.Entries[0].Message.Content, "history benchmark-history-00 message ") {
		b.Fatalf("prepared message page does not contain the target session content")
	}
	listed, err := store.Query(session.SessionQuery{
		Scope:         session.SessionScopeCWD,
		CWD:           root,
		TranscriptDir: root,
		Limit:         benchmarkHistorySessions,
		ScanLimit:     benchmarkHistorySessions * 2,
	})
	if err != nil {
		b.Fatalf("list prepared sessions: %v", err)
	}
	if len(listed.Sessions) != benchmarkHistorySessions {
		b.Fatalf("prepared session list has %d sessions, want %d", len(listed.Sessions), benchmarkHistorySessions)
	}
	targetInfo, ok := storageBenchmarkSession(listed.Sessions, "benchmark-history-00")
	if !ok {
		b.Fatalf("prepared session list does not include the target session")
	}

	return storageBenchmarkFixture{store: store, root: root, sessionID: "benchmark-history-00", pagePath: paths[0], messageCount: messageCount, sessionInfo: targetInfo}
}

func benchmarkStorageAppend(b *testing.B, fixture storageBenchmarkFixture) {
	b.Helper()
	recorder, err := fixture.store.OpenRecorder(fixture.sessionID, fixture.root)
	if err != nil {
		b.Fatalf("open append recorder: %v", err)
	}
	b.SetBytes(int64(len(benchmarkAppendMessageContents)))
	b.ResetTimer()
	for b.Loop() {
		if err := recorder.RecordMessages([]*schema.Message{schema.UserMessage(benchmarkAppendMessageContents)}); err != nil {
			b.Fatalf("append message: %v", err)
		}
	}
	b.StopTimer()
	if err := recorder.Close(); err != nil {
		b.Fatalf("close append recorder: %v", err)
	}
	full, err := fixture.store.InspectFull(fixture.sessionInfo)
	if err != nil {
		b.Fatalf("inspect appended session: %v", err)
	}
	if len(full.Messages) != fixture.messageCount+b.N {
		b.Fatalf("appended session has %d messages, want %d", len(full.Messages), fixture.messageCount+b.N)
	}
	if got := full.Messages[len(full.Messages)-1].Content; got != benchmarkAppendMessageContents {
		b.Fatalf("appended session final message = %q, want %q", got, benchmarkAppendMessageContents)
	}
}

func storageBenchmarkSession(sessions []session.SessionInfo, sessionID string) (session.SessionInfo, bool) {
	for _, info := range sessions {
		if info.SessionID == sessionID {
			return info, true
		}
	}
	return session.SessionInfo{}, false
}

func benchmarkStorageList(b *testing.B, fixture storageBenchmarkFixture) {
	b.Helper()
	query := session.SessionQuery{
		Scope:         session.SessionScopeCWD,
		CWD:           fixture.root,
		TranscriptDir: fixture.root,
		Limit:         benchmarkHistorySessions,
		ScanLimit:     benchmarkHistorySessions * 2,
	}
	b.ResetTimer()
	for b.Loop() {
		page, err := fixture.store.Query(query)
		if err != nil {
			b.Fatalf("list sessions: %v", err)
		}
		if len(page.Sessions) != benchmarkHistorySessions {
			b.Fatalf("list sessions returned %d sessions, want %d", len(page.Sessions), benchmarkHistorySessions)
		}
	}
}

func benchmarkStoragePage(b *testing.B, fixture storageBenchmarkFixture) {
	b.Helper()
	b.ResetTimer()
	for b.Loop() {
		page := loadStorageBenchmarkPage(b, fixture.store, fixture.pagePath)
		if len(page.Entries) != benchmarkHistoryPageSize {
			b.Fatalf("message page returned %d messages, want %d", len(page.Entries), benchmarkHistoryPageSize)
		}
	}
}

func loadStorageBenchmarkPage(b testing.TB, store session.Storage, path string) *transcript.MessagePageResult {
	b.Helper()
	page, err := store.LoadMessagePage(transcript.MessagePageRequest{
		Path:  path,
		Limit: benchmarkHistoryPageSize,
	})
	if err != nil {
		b.Fatalf("load message page %q: %v", path, err)
	}
	return page
}
