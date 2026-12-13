package api_service

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

func admitAuditExecution(t *testing.T, owner, executionID, username string, id any) model.QuestionAgentExecutionOutbox {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	c.Set("username", username)
	c.Set("user_id", id)
	in := QueryInput{Query: "hello", Id: 987654321, ClientTurnID: executionID, Mode: "instant", Tool: "ChatAgent"}
	target := v1SubmissionTarget{dialogueID: "dialogue-" + executionID, operation: "append", mode: in.Mode}
	if _, err := NewService().admitExecutionCommand(c, owner, in, target, AgentPermissionResolution{}, false, "chat"); err != nil {
		t.Fatal(err)
	}
	c.Set("username", "reused")
	c.Set("user_id", int64(999))
	var row model.QuestionAgentExecutionOutbox
	if err := model.Default().Where("user_name = ? AND execution_id = ?", owner, executionID).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

// Inspect the exact context received by SqlLogger.Trace. Only synthetic SQLite
// values are interpolated here so we can check the owner of each statement.
type executionSQLTrace struct {
	logger.Interface
	check func(context.Context, string)
}

func (l executionSQLTrace) Trace(ctx context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	l.check(ctx, sql)
}

func auditExecutionBot(executionID string) *fakeExecutionRuntimeV2 {
	return &fakeExecutionRuntimeV2{
		admission: &rxBot.ExecutionAdmissionResponseV2{SchemaVersion: 2, ExecutionID: executionID, RunID: "run-audit", Status: "queued"},
		page: &rxBot.ExecutionEventPageV2{SchemaVersion: 2, ExecutionID: executionID, NextAfterSeq: 1, Items: []rxBot.ExecutionEventV2{{
			SchemaVersion: 2, ExecutionID: executionID, Seq: 1, EventID: "event-terminal", Type: "execution.succeeded",
		}}},
		snapshot: &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: executionID, Status: "succeeded", LatestSeq: 1,
			Terminal: &rxBot.ExecutionTerminalV2{Status: "succeeded"},
		},
	}
}

func TestExecutionAuditWorkerSQL(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	const executionID = "turn-audit"
	row := admitAuditExecution(t, "alice", executionID, "alice", int64(712345678))
	admitAuditExecution(t, "alice", executionID, "alice", int64(999))
	admitAuditExecution(t, "bob", executionID, "bob", 822)
	admitAuditExecution(t, "carol", executionID, "other", int64(933))
	admitAuditExecution(t, "dana", executionID, "dana", nil)

	fake := auditExecutionBot(executionID)
	service := &Service{runtimeClient: fake}
	worker, _ := gin.CreateTestContext(httptest.NewRecorder())
	worker.Set("username", "unrelated")
	worker.Set("user_id", int64(123))
	ctx, cancel := context.WithTimeout(worker, time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()
	seen := map[string]int{}
	model.Default().Logger = executionSQLTrace{logger.Discard, func(sqlCtx context.Context, sql string) {
		if got, ok := sqlCtx.Deadline(); !ok || !got.Equal(deadline) || sqlCtx.Done() != ctx.Done() {
			t.Error("worker cancellation or deadline lost")
		}
		var want string
		var wantID int64
		for owner, id := range map[string]int64{"alice": 712345678, "bob": 822} {
			if strings.Contains(sql, owner) {
				want, wantID = owner, id
			}
		}
		name, _ := sqlCtx.Value("username").(string)
		id, _ := sqlCtx.Value("user_id").(int64)
		if name != want || id != wantID {
			t.Errorf("%s actor = (%q, %d), want (%q, %d)", strings.Fields(sql)[0], name, id, want, wantID)
		}
		seen[want]++
	}}
	stats, err := service.DispatchExecutionOutboxOnce(ctx, "dispatcher")
	if err != nil || stats.Acknowledged != 4 || seen["alice"] == 0 || seen["bob"] == 0 {
		t.Fatalf("dispatch = %+v, err = %v, seen = %v", stats, err, seen)
	}
	clear(seen)
	stats, err = service.ProjectExecutionsOnce(ctx)
	if err != nil || stats.Projected != 4 || seen["alice"] == 0 || seen["bob"] == 0 {
		t.Fatalf("projection = %+v, err = %v, seen = %v", stats, err, seen)
	}
	model.Default().Logger = logger.Discard
	history, err := service.ConversationHistoryV2(ctx, "alice", "dialogue-"+executionID)
	if err != nil || len(history.Executions) != 1 || len(history.Executions[0].Events) != 1 || len(fake.admitRequests) != 4 {
		t.Fatalf("missing history, events or Bot requests: %v", err)
	}
	visible, err := json.Marshal([]any{row, fake.admitRequests, history})
	if err != nil || strings.Contains(string(visible), "audit_user_id") || strings.Contains(string(visible), "712345678") {
		t.Fatalf("private actor exposed outside command: %v", err)
	}
}

func TestExecutionAuditMismatchedCommand(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	for turn, raw := range map[string]string{
		"turn-owner":  `{"owner_ref":"other","execution_id":"turn-owner","audit_user_id":712}`,
		"turn-wrong":  `{"owner_ref":"alice","execution_id":"another","audit_user_id":712}`,
		"turn-broken": `{"owner_ref":"alice","execution_id":"turn-broken","audit_user_id":712,"mode":[]}`,
	} {
		admitAuditExecution(t, "alice", turn, "alice", int64(711))
		if err := model.Default().Model(&model.QuestionAgentExecutionOutbox{}).
			Where("execution_id = ?", turn).Update("command_json", raw).Error; err != nil {
			t.Fatal(err)
		}
	}
	fake := &fakeExecutionRuntimeV2{pageErr: errors.New("unavailable")}
	service := &Service{runtimeClient: fake}
	model.Default().Logger = executionSQLTrace{logger.Discard, func(ctx context.Context, _ string) {
		name, _ := ctx.Value("username").(string)
		id, _ := ctx.Value("user_id").(int64)
		if name != "" || id != 0 {
			t.Errorf("unverified actor = (%q, %d)", name, id)
		}
	}}
	stats, err := service.DispatchExecutionOutboxOnce(context.Background(), "dispatcher")
	if err != nil || stats.Rejected != 3 || len(fake.admitRequests) != 0 {
		t.Fatalf("dispatch = %+v, err = %v", stats, err)
	}
	if err := model.Default().Model(&model.QuestionAgentExecutionAdmission{}).
		Where("user_name = ?", "alice").Updates(map[string]any{"terminal_status": nil, "bot_run_id": "run"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.Default().Create(&model.QuestionAgentExecutionAdmission{
		UserName: "alice", ExecutionID: "turn-no-command", Status: "running", BotRunID: nullableString("run"),
	}).Error; err != nil {
		t.Fatal(err)
	}
	stats, err = service.ProjectExecutionsOnce(context.Background())
	if !errors.Is(err, fake.pageErr) || stats.Claimed != 4 {
		t.Fatalf("projection = %+v, err = %v", stats, err)
	}
}

type countedExecutionLogger struct {
	*db.SqlLogger
	statements int
}

func (l *countedExecutionLogger) Trace(ctx context.Context, start time.Time, fc func() (string, int64), err error) {
	l.statements++
	l.SqlLogger.Trace(ctx, start, fc, err)
}

func TestExecutionAuditFailureSQL(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	gdb := model.Default()
	if err := gdb.Exec(`CREATE TABLE sql_operation_logs (id INTEGER PRIMARY KEY, user_id INTEGER, user_email TEXT,
		operation_type TEXT, table_name TEXT, sql_content TEXT, duration INTEGER, status TEXT, error_message TEXT, created_at DATETIME)`).Error; err != nil {
		t.Fatal(err)
	}
	// Wait for each asynchronous audit insert without polling the database.
	logged := make(chan struct{}, 64)
	if err := gdb.Callback().Create().After("gorm:commit_or_rollback_transaction").Register("test:audit", func(tx *gorm.DB) {
		if tx.Statement.Table == "sql_operation_logs" {
			logged <- struct{}{}
		}
	}); err != nil {
		t.Fatal(err)
	}
	audit := &countedExecutionLogger{SqlLogger: db.NewSqlLogger(logger.New(log.Default(), logger.Config{
		LogLevel: logger.Silent, ParameterizedQueries: true,
	}))}
	gdb.Logger = audit
	admitAuditExecution(t, "alice", "turn-failure", "alice", int64(712345678))
	fake := auditExecutionBot("turn-failure")
	fake.admitErr = errors.New("unknown delivery")
	fake.pageErr = errors.New("unavailable")
	service := &Service{runtimeClient: fake}
	stats, err := service.DispatchExecutionOutboxOnce(context.Background(), "dispatcher")
	if err != nil || stats.Reconciled != 1 {
		t.Fatalf("dispatch = %+v, err = %v", stats, err)
	}
	stats, err = service.ProjectExecutionsOnce(context.Background())
	if !errors.Is(err, fake.pageErr) || stats.Claimed != 1 {
		t.Fatalf("projection = %+v, err = %v", stats, err)
	}
	quiet := gdb.Session(&gorm.Session{Logger: logger.Discard})
	if err := quiet.Model(&model.QuestionAgentExecutionAdmission{}).
		Where("execution_id = ?", "turn-failure").UpdateColumn("next_projection_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	fake.pageErr = nil
	stats, err = service.ProjectExecutionsOnce(context.Background())
	if err != nil || stats.Projected != 1 {
		t.Fatalf("retry = %+v, err = %v", stats, err)
	}
	timeout := time.After(3 * time.Second)
	for i := range audit.statements {
		select {
		case <-logged:
		case <-timeout:
			t.Fatalf("only %d of %d statements audited", i, audit.statements)
		}
	}
	var rows []model.SqlOperationLog
	if err := quiet.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var writes int
	for _, row := range rows {
		if strings.Contains(row.SqlContent, "audit_user_id") || strings.Contains(row.SqlContent, "712345678") || strings.Contains(row.SqlContent, "alice") {
			t.Errorf("%s %s: actor in SQL text", row.OperationType, row.Table)
		}
		if row.OperationType == "UPDATE" && strings.HasPrefix(row.Table, "question_agent_execution_") {
			writes++
			if row.UserEmail != "alice" || row.UserId != 712345678 {
				t.Errorf("%s update missing original actor", row.Table)
			}
		}
	}
	if writes != 8 { // Dispatch and failure (3), failed projection (2), successful retry (3).
		t.Fatalf("execution updates audited = %d, want 8", writes)
	}
}

func TestExecutionAuditPrivateCommand(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	var fingerprint string
	for _, tc := range []struct {
		turn, name string
		id         any
		want       string
	}{
		{"turn-int64", "alice", int64(712345678), "712345678"},
		{"turn-int", "alice", 42, "42"},
		{"turn-float", "alice", float64(43), "43"},
		{"turn-fraction", "alice", 4.5, ""},
		{"turn-imprecise", "alice", float64(1 << 53), ""},
		{"turn-negative", "alice", int64(-7), ""},
		{"turn-zero", "alice", 0, ""},
		{"turn-string", "alice", "42", ""},
		{"turn-missing", "alice", nil, ""},
		{"turn-other", "bob", int64(23), ""},
	} {
		row := admitAuditExecution(t, "alice", tc.turn, tc.name, tc.id)
		var command struct {
			AuditUserID json.RawMessage `json:"audit_user_id"`
			Fingerprint string          `json:"fingerprint"`
		}
		if err := json.Unmarshal([]byte(row.CommandJSON), &command); err != nil {
			t.Fatal(err)
		}
		if string(command.AuditUserID) != tc.want {
			t.Errorf("%s: incorrect private audit id", tc.turn)
		}
		if fingerprint == "" {
			fingerprint = command.Fingerprint
		}
		if command.Fingerprint == "" || command.Fingerprint != fingerprint {
			t.Errorf("%s: audit attribution changed fingerprint", tc.turn)
		}
	}
}
