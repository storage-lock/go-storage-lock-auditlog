// Package go_storage_lock_auditlog 提供审计日志监听器。
//
// 把 storage-lock 事件流按 JSON Lines 追加写入任意 io.Writer（文件/stdout/管道）。
// 每条事件一行，保留 root_id 用于把一次操作的整颗事件树串起来，谁、何时、
// 对哪把锁、做了什么、成败如何、耗时多少，都落在审计日志里，供合规审计与
// 事后追溯。不记录敏感业务字段，lock_id/owner_id 由调用方自行决定是否脱敏。
package go_storage_lock_auditlog

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/storage-lock/go-events"
)

const AuditLoggerName = "storage-lock-auditlog"

// AuditLogger 把事件流转成一行 JSON 追加到 writer。
type AuditLogger struct {
	mu          sync.Mutex
	w           io.Writer
	types       map[events.EventType]bool // 为空表示不过滤
	writeErrors atomic.Uint64
}

var _ events.Listener = &AuditLogger{}

// NewAuditLogger 创建审计日志监听器，事件会追加写到 w。
func NewAuditLogger(w io.Writer) *AuditLogger {
	if w == nil {
		w = io.Discard
	}
	return &AuditLogger{w: w}
}

// NewFileAuditLogger 创建写入文件的审计日志监听器（追加模式，自动建目录）。
func NewFileAuditLogger(path string) (*AuditLogger, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return NewAuditLogger(f), nil
}

// WithTypeFilter 返回只记录指定类型事件的副本；不影响原 logger。
func (x *AuditLogger) WithTypeFilter(types ...events.EventType) *AuditLogger {
	filtered := make(map[events.EventType]bool, len(types))
	for _, t := range types {
		filtered[t] = true
	}
	return &AuditLogger{w: x.w, types: filtered}
}

func (x *AuditLogger) Name() string { return AuditLoggerName }

// WriteErrors 返回写入失败的累计次数（写入失败不影响锁服务运行）。
func (x *AuditLogger) WriteErrors() uint64 { return x.writeErrors.Load() }

// On 每次事件触发时写一行 JSON。
func (x *AuditLogger) On(_ context.Context, e *events.Event) {
	if e == nil {
		return
	}
	if len(x.types) > 0 && !x.types[e.EventType] {
		return
	}
	line := marshalLine(e)
	if len(line) == 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, err := x.w.Write(append(line, '\n')); err != nil {
		x.writeErrors.Add(1)
	}
}

// auditLine 是审计日志的一行。所有用户可控字段都作为字符串/简单类型输出。
type auditLine struct {
	Time        string        `json:"time"`
	EventID     string        `json:"event_id"`
	RootID      string        `json:"root_id"`
	ParentID    string        `json:"parent_id,omitempty"`
	IsRoot      bool          `json:"is_root"`
	EventType   string        `json:"event_type"`
	LockID      string        `json:"lock_id,omitempty"`
	OwnerID     string        `json:"owner_id,omitempty"`
	Storage     string        `json:"storage,omitempty"`
	WatchDogID  string        `json:"watch_dog_id,omitempty"`
	Result      string        `json:"result"`
	DurationMS  int64         `json:"duration_ms"`
	Actions     []auditAction `json:"actions,omitempty"`
}

type auditAction struct {
	Name       string `json:"name"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

func eventTypeName(t events.EventType) string {
	// EventType.String() 与审计线格式保持一致：create/lock/unlock/watchdog，
	// 并覆盖新增语义类型 expired/busy/renewed/lost/wait_changed。
	return t.String()
}

func marshalLine(e *events.Event) []byte {
	line := auditLine{
		Time:      time.Now().UTC().Format(time.RFC3339Nano),
		EventID:   e.ID,
		RootID:    e.RootID,
		ParentID:  e.ParentID,
		IsRoot:    e.IsRootEvent(),
		EventType: eventTypeName(e.EventType),
		LockID:    e.LockId,
		OwnerID:   e.OwnerId,
		Storage:   e.StorageName,
		WatchDogID: e.WatchDogId,
		Result:    "success",
	}
	if e.Err != nil {
		line.Result = "error"
	}
	if e.StartTime != nil && e.EndTime != nil {
		line.DurationMS = e.EndTime.Sub(*e.StartTime).Milliseconds()
	}
	for _, a := range e.Actions {
		if a == nil {
			continue
		}
		item := auditAction{Name: a.Name, DurationMS: a.Cost().Milliseconds()}
		if a.Err != nil {
			item.Error = a.Err.Error()
			line.Result = "error"
		}
		line.Actions = append(line.Actions, item)
	}
	raw, err := json.Marshal(line)
	if err != nil {
		return nil
	}
	return raw
}