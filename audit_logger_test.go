package go_storage_lock_auditlog

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/storage-lock/go-events"
)

func TestAuditLogger_WritesJSONLines(t *testing.T) {
	var buf bytes.Buffer
	logger := NewAuditLogger(&buf)
	if logger.Name() != AuditLoggerName {
		t.Fatalf("unexpected name: %s", logger.Name())
	}

	ctx := context.Background()
	e := events.NewEvent("audit-lock")
	e.SetType(events.EventTypeLock).SetStorageName("memory").SetOwnerId("svc-a")
	e.AddActionByName("StorageLock.Lock.Begin.Success")

	logger.On(ctx, e)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expect 1 line, got %d: %q", len(lines), buf.String())
	}
	line := lines[0]
	for _, want := range []string{`"lock_id":"audit-lock"`, `"owner_id":"svc-a"`, `"event_type":"lock"`,
		`"storage":"memory"`, `"is_root":true`, `"result":"success"`} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %s: %s", want, line)
		}
	}
}

func TestAuditLogger_RecordsError(t *testing.T) {
	var buf bytes.Buffer
	logger := NewAuditLogger(&buf)

	e := events.NewEvent("err-lock").SetType(events.EventTypeLock)
	e.AddAction(events.NewAction("StorageLock.Lock.Begin.Error").SetErr(errors.New("boom")))
	logger.On(context.Background(), e)

	line := strings.TrimSpace(buf.String())
	if !strings.Contains(line, `"result":"error"`) || !strings.Contains(line, `"error":"boom"`) {
		t.Fatalf("error not recorded: %s", line)
	}
}

func TestAuditLogger_TypeFilter(t *testing.T) {
	var buf bytes.Buffer
	logger := NewAuditLogger(&buf).WithTypeFilter(events.EventTypeLock, events.EventTypeUnlock)

	logger.On(context.Background(), events.NewEvent("a").SetType(events.EventTypeLock))
	logger.On(context.Background(), events.NewEvent("b").SetType(events.EventTypeWatchDog))
	logger.On(context.Background(), events.NewEvent("c").SetType(events.EventTypeUnlock))

	if got := strings.Count(buf.String(), "\n"); got != 2 {
		t.Fatalf("expect 2 filtered lines, got %d: %q", got, buf.String())
	}
}

func TestAuditLogger_FileAppendsAndCreatesDirs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "locks.jsonl")
	logger, err := NewFileAuditLogger(path)
	if err != nil {
		t.Fatal(err)
	}
	logger.On(context.Background(), events.NewEvent("f1").SetType(events.EventTypeLock))

	logger2, err := NewFileAuditLogger(path)
	if err != nil {
		t.Fatal(err)
	}
	logger2.On(context.Background(), events.NewEvent("f2").SetType(events.EventTypeUnlock))

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "\n"); got != 2 {
		t.Fatalf("expect 2 lines appended, got %d", got)
	}
}
