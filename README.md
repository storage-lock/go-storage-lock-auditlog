# Storage Lock Audit Log

审计日志监听器：把 storage-lock 事件流按 **JSON Lines** 追加写入任意 `io.Writer`
（文件 / stdout / 管道），供合规审计与事后追溯。

## 快速开始

```go
audit, _ := auditlog.NewFileAuditLogger("/var/log/storage-lock/audit.jsonl")
options := storage_lock.NewStorageLockOptionsWithLockId("my-lock")
options.EventListeners = append(options.EventListeners, audit)
lock, _ := storage_lock.NewStorageLockWithOptions(storage, options)
```

也可以直接写入 stdout，或加上事件类型过滤（例如跳过 WatchDog 高频事件）：

```go
logger := auditlog.NewAuditLogger(os.Stdout).WithTypeFilter(
    events.EventTypeCreateLock, events.EventTypeLock, events.EventTypeUnlock)
```

## 行格式

每条事件一行，`root_id` 用于把一次操作的整颗事件树串起来：

```json
{"time":"2026-10-14T08:00:00.000Z","event_id":"...","root_id":"...","parent_id":"...","is_root":true,
 "event_type":"lock","lock_id":"my-lock","owner_id":"...","storage":"memory","result":"success",
 "duration_ms":12,"actions":[{"name":"StorageLock.Lock.Begin.Success","duration_ms":12}]}
```

- `result`：整条事件有任一 action 报错即为 `error`，否则 `success`。
- 不记录敏感业务字段；lock_id / owner_id 是否脱敏由调用方决定。
- 写入失败只累计到 `WriteErrors()`，不影响锁服务本身运行。
