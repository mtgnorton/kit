package gormasynqx

import (
	"context"
	"errors"
	"testing"
	"time"

	"gitlab.fx696.com/trade/kit/asynqx"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newTestStore(t *testing.T) (*Store, *gorm.DB) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	store, err := NewStore(db)
	if err != nil {
		t.Fatalf("new store failed: %v", err)
	}
	return store, db
}

func TestStoreQueuedRunningSuccessFlow(t *testing.T) {
	store, db := newTestStore(t)

	rec := NewCreatedRecord("biz-1", "mail:send", "critical")
	if err := db.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}

	if err := store.MarkQueued(context.Background(), asynqx.MarkQueuedInput{
		Ref:      asynqx.TaskRef{BizID: "biz-1"},
		TaskID:   "task-1",
		TaskType: "mail:send",
		Queue:    "critical",
		QueuedAt: time.Now(),
	}); err != nil {
		t.Fatalf("MarkQueued failed: %v", err)
	}

	if err := store.MarkRunning(context.Background(), asynqx.MarkRunningInput{
		TaskID:    "task-1",
		RunningAt: time.Now(),
	}); err != nil {
		t.Fatalf("MarkRunning failed: %v", err)
	}

	if err := store.MarkSuccess(context.Background(), asynqx.MarkSuccessInput{
		TaskID:     "task-1",
		FinishedAt: time.Now(),
	}); err != nil {
		t.Fatalf("MarkSuccess failed: %v", err)
	}

	var got TaskRecord
	if err := db.Where("biz_id = ?", "biz-1").First(&got).Error; err != nil {
		t.Fatalf("query record failed: %v", err)
	}
	if got.Status != string(asynqx.TaskStateSuccess) {
		t.Fatalf("status = %q, want %q", got.Status, asynqx.TaskStateSuccess)
	}
	if got.TaskID == nil || *got.TaskID != "task-1" {
		t.Fatalf("task_id = %v, want task-1", got.TaskID)
	}
	if got.QueuedAt == nil || got.RunningAt == nil || got.FinishedAt == nil {
		t.Fatalf("timestamps not set, record = %+v", got)
	}
}

func TestStoreFailedFlow(t *testing.T) {
	store, db := newTestStore(t)

	rec := NewCreatedRecord("biz-2", "mail:send", "default")
	if err := db.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}

	if err := store.MarkQueued(context.Background(), asynqx.MarkQueuedInput{
		Ref:    asynqx.TaskRef{BizID: "biz-2"},
		TaskID: "task-2",
	}); err != nil {
		t.Fatalf("MarkQueued failed: %v", err)
	}
	if err := store.MarkRunning(context.Background(), asynqx.MarkRunningInput{
		TaskID: "task-2",
	}); err != nil {
		t.Fatalf("MarkRunning failed: %v", err)
	}
	if err := store.MarkFailed(context.Background(), asynqx.MarkFailedInput{
		TaskID:    "task-2",
		LastError: "retry exhausted",
	}); err != nil {
		t.Fatalf("MarkFailed failed: %v", err)
	}

	var got TaskRecord
	if err := db.Where("biz_id = ?", "biz-2").First(&got).Error; err != nil {
		t.Fatalf("query record failed: %v", err)
	}
	if got.Status != string(asynqx.TaskStateFailed) {
		t.Fatalf("status = %q, want %q", got.Status, asynqx.TaskStateFailed)
	}
	if got.LastError != "retry exhausted" {
		t.Fatalf("last_error = %q, want retry exhausted", got.LastError)
	}
	if got.FinishedAt == nil || got.LastFailedAt == nil {
		t.Fatalf("failed timestamps not set, record = %+v", got)
	}
}

func TestStoreMarkQueuedRequiresCreatedState(t *testing.T) {
	store, db := newTestStore(t)

	taskID := "task-3"
	rec := TaskRecord{
		BizID:     "biz-3",
		TaskID:    &taskID,
		TaskType:  "mail:send",
		QueueName: "default",
		Status:    string(asynqx.TaskStateQueued),
	}
	if err := db.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}

	err := store.MarkQueued(context.Background(), asynqx.MarkQueuedInput{
		Ref:    asynqx.TaskRef{BizID: "biz-3"},
		TaskID: "task-3",
	})
	if !errors.Is(err, ErrTaskRecordNotFound) {
		t.Fatalf("err = %v, want ErrTaskRecordNotFound", err)
	}
}

func TestAutoMigrateNilDB(t *testing.T) {
	err := AutoMigrate(nil)
	if !errors.Is(err, ErrNilDB) {
		t.Fatalf("err = %v, want ErrNilDB", err)
	}
}
