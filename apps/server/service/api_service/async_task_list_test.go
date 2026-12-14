package api_service

import (
	"context"
	"testing"

	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// setupAsyncListDB creates a table with every column mapped by
// ApiAsyncTaskListResponse. A minimal DDL missing task_log etc. would make
// Find(&[]ApiAsyncTaskListResponse) fail with "no such column".
func setupAsyncListDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	ddl := `CREATE TABLE question_agent_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		dialogue_id TEXT, f_id INTEGER DEFAULT 0, server_id TEXT, bot_run_id TEXT,
		user_name TEXT, query TEXT, answer TEXT, task_id TEXT, task_log TEXT,
		file_name TEXT, upload_path TEXT, download_path TEXT, compute_resource TEXT,
		server_file_path TEXT, tool_name TEXT, status TEXT, log_status TEXT,
		reaction_type TEXT, created_at DATETIME, updated_at DATETIME, delete_at DATETIME
	)`
	if err := gdb.Exec(ddl).Error; err != nil {
		t.Fatalf("ddl: %v", err)
	}
	db.Set("phytomni-server", gdb)
	return gdb
}

func TestAsyncTaskListCombinesOwnedTasksAndCancelsOnlyBoundExecutions(t *testing.T) {
	ctx := context.Background()
	service, _, turnID := admittedExecutionForWorker(t, "turn-listed")
	gdb := model.DB(ctx)
	if err := gdb.Exec(`INSERT INTO question_agent_logs
		(id, dialogue_id, user_name, task_id, status, created_at, delete_at) VALUES
		(101, 'history', 'alice', 'old-a', 'RUNNING', '2000-01-01', NULL),
		(102, 'private', 'bob', 'old-b', 'RUNNING', '2000-01-01', NULL),
		(103, 'deleted', 'alice', 'old-c', 'RUNNING', '2000-01-01', '2000-01-02')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO conversation_turns_v2
		(id, user_name, execution_id, dialogue_id, operation, query, title_query, tool_name, mode, status, created_at, updated_at, delete_at) VALUES
		(201, 'alice', 'turn-unbound', 'extra', 'append', 'extra', '', 'ReviewAgent', 'expert', 'running', '2001-01-01', '2001-01-01', NULL),
		(202, 'bob', 'turn-listed', 'private', 'append', 'private', '', 'ChatAgent', 'instant', 'running', '2001-01-01', '2001-01-01', NULL),
		(203, 'alice', 'turn-deleted', 'gone', 'append', 'gone', '', 'ChatAgent', 'instant', 'running', '2001-01-01', '2001-01-01', '2001-01-02')`).Error; err != nil {
		t.Fatal(err)
	}
	first, total, pages, err := service.AsyncTaskList(ctx, "alice", 1, 2)
	if err != nil || total != 3 || pages != 2 || len(first) != 2 {
		t.Fatalf("first page: total=%d pages=%d rows=%d err=%v", total, pages, len(first), err)
	}
	if first[0].Id != turnID || first[0].Status != "PREPARING" || first[0].ExecutionID != "turn-listed" ||
		first[0].DialogueId != "dialogue-worker" || first[0].Query != "hello" ||
		first[1].Id != 201 || first[1].ExecutionID != "" || first[1].Status != "RUNNING" {
		t.Fatalf("incorrect turn bindings: %+v %+v", first[0], first[1])
	}
	second, _, _, err := service.AsyncTaskList(ctx, "alice", 2, 2)
	if err != nil || len(second) != 1 || second[0].Id != 101 || second[0].ExecutionID != "" || second[0].TaskId != "old-a" {
		t.Fatalf("legacy page: rows=%+v err=%v", second, err)
	}
	bob, _, _, err := service.AsyncTaskList(ctx, "bob", 1, 10)
	if err != nil || len(bob) != 2 || bob[0].Id != 202 || bob[0].ExecutionID != "" {
		t.Fatalf("cross-owner binding: rows=%+v err=%v", bob, err)
	}
	if _, err := service.ExecutionCancelV2(ctx, "alice", first[0].ExecutionID, rxBot.ExecutionCancelRequestV2{RequestID: "cancel-listed"}); err != nil {
		t.Fatal(err)
	}
	after, _, _, err := service.AsyncTaskList(ctx, "alice", 1, 2)
	if err != nil || len(after) != 2 || after[0].Status != "CANCELLED" {
		t.Fatalf("cancelled execution missing: rows=%+v err=%v", after, err)
	}
}

func TestAsyncTaskListRejectsMismatchedExecutionBindings(t *testing.T) {
	ctx := context.Background()
	for _, field := range []string{"turn_id", "dialogue_id"} {
		t.Run(field, func(t *testing.T) {
			service, _, _ := admittedExecutionForWorker(t, "turn-bind")
			admission := model.DB(ctx).Model(&model.QuestionAgentExecutionAdmission{}).Where("execution_id = ?", "turn-bind")
			if err := admission.Update(field, nil).Error; err != nil {
				t.Fatal(err)
			}
			rows, _, _, err := service.AsyncTaskList(ctx, "alice", 1, 10)
			if err != nil || len(rows) != 1 || rows[0].ExecutionID != "" {
				t.Fatalf("unverified %s: rows=%+v err=%v", field, rows, err)
			}
		})
	}
}

func TestAsyncTaskListPreservesPartialTerminalOutcome(t *testing.T) {
	ctx := context.Background()
	service, _, _ := admittedExecutionForWorker(t, "turn-partial")
	if err := model.DB(ctx).Model(&model.QuestionAgentExecutionAdmission{}).
		Where("execution_id = ?", "turn-partial").Update("terminal_status", "partial").Error; err != nil {
		t.Fatal(err)
	}
	rows, _, _, err := service.AsyncTaskList(ctx, "alice", 1, 10)
	if err != nil || len(rows) != 1 || rows[0].Status != "PARTIAL" {
		t.Fatalf("partial terminal not preserved: rows=%+v err=%v", rows, err)
	}
}

// AsyncTaskList must enforce cross-user list isolation: both the total from
// Count and the rows from the paged Find can only be the caller's own tasks —
// another user's tasks must never leak out.
func TestApiAsyncTaskList_ScopesToOwner(t *testing.T) {
	gdb := setupAsyncListDB(t)
	if err := gdb.Exec(`INSERT INTO question_agent_logs
		(id, dialogue_id, f_id, user_name, task_id, status, created_at) VALUES
		(1, 'dlg-a1', 0, 'alice', 't-a1', 'SUCCEEDED', '2026-01-01 00:00:00'),
		(2, 'dlg-a2', 0, 'alice', 't-a2', 'RUNNING',   '2026-01-01 00:01:00'),
		(3, 'dlg-b1', 0, 'bob',   't-b1', 'SUCCEEDED', '2026-01-01 00:02:00'),
		(4, 'dlg-b2', 0, 'bob',   't-b2', 'FAILED',    '2026-01-01 00:03:00')`).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	ps := NewService()
	list, total, _, err := ps.AsyncTaskList(context.Background(), "alice", 1, 10)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if total != 2 {
		t.Errorf("count must be scoped to alice (expected 2), got %d — cross-user count leak", total)
	}
	for _, v := range list {
		if v.UserName != "alice" {
			t.Errorf("cross-user list leak: alice's list returned id=%d owned by %q", v.Id, v.UserName)
		}
	}
	if len(list) != 2 {
		t.Errorf("expected exactly alice's 2 rows, got %d", len(list))
	}
}

// TestAsyncTaskListIncludesRunOnlyRemoteRow keeps the async surface anchored
// on the umbrella Bot run id. A modern remote row may have neither legacy
// server_id nor child task_id, but it must remain visible to its owner.
func TestAsyncTaskListIncludesRunOnlyRemoteRow(t *testing.T) {
	gdb := setupAsyncListDB(t)
	if err := gdb.Exec(`INSERT INTO question_agent_logs
		(id, dialogue_id, f_id, user_name, bot_run_id, task_id, server_id, status, created_at) VALUES
		(10, 'dlg-run-only', 0, 'alice', 'run-only', '', '', 'RUNNING', '2026-01-01 00:00:00'),
		(11, 'dlg-foreign', 0, 'bob', 'run-only', '', '', 'RUNNING', '2026-01-01 00:01:00'),
		(12, 'dlg-blank', 0, 'alice', '', '', '', 'RUNNING', '2026-01-01 00:02:00')`).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	list, total, _, err := NewService().AsyncTaskList(context.Background(), "alice", 1, 10)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("run-only owner row missing: total=%d len=%d list=%+v", total, len(list), list)
	}
	if list[0].Id != 10 || list[0].UserName != "alice" {
		t.Fatalf("unexpected run-only row: %+v", list[0])
	}
}

// Parent dialogue enrichment must remain owner-scoped. A malformed child row
// pointing at another user's parent may stay in the owner's list, but it must
// not copy the foreign dialogue id into the response or fail the whole list.
func TestAsyncTaskListDoesNotEnrichFromForeignParent(t *testing.T) {
	gdb := setupAsyncListDB(t)
	if err := gdb.Exec(`INSERT INTO question_agent_logs
		(id, dialogue_id, f_id, user_name, task_id, status, created_at) VALUES
		(20, 'dlg-bob', 0, 'bob',   't-parent', 'SUCCEEDED', '2026-01-01 00:00:00'),
		(21, 'dlg-alice-child', 20, 'alice', 't-child', 'RUNNING', '2026-01-01 00:01:00')`).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	list, total, _, err := NewService().AsyncTaskList(context.Background(), "alice", 1, 10)
	if err != nil {
		t.Fatalf("foreign parent must not fail owner list: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("unexpected owner list: total=%d len=%d list=%+v", total, len(list), list)
	}
	if list[0].Id != 21 || list[0].FDialogueId != "" {
		t.Fatalf("foreign dialogue id leaked into task row: %+v", list[0])
	}
}
