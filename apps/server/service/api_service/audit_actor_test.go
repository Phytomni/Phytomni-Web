package api_service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

const (
	auditOwner   = "alice@example.com"
	auditOwnerID = int64(7)
)

// auditSQL turns on the production SQL audit logger for an already seeded test
// database and returns a session whose own reads are not audited.
func auditSQL(t *testing.T, gdb *gorm.DB) *gorm.DB {
	t.Helper()
	if err := gdb.Exec(`CREATE TABLE sql_operation_logs (id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER, user_email TEXT, operation_type TEXT, table_name TEXT, sql_content TEXT,
		duration INTEGER, status TEXT, error_message TEXT, created_at DATETIME)`).Error; err != nil {
		t.Fatalf("create audit table: %v", err)
	}
	quiet := gdb.Session(&gorm.Session{Logger: logger.Discard})
	gdb.Logger = db.NewSqlLogger(logger.Default.LogMode(logger.Silent))
	return quiet
}

func requestFrom(email string, id int64) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/conversations/0/messages", nil)
	c.Set("username", email)
	c.Set("user_id", id)
	return c
}

// reuseForAnotherRequest does what gin does to a pooled context once the
// handler has returned: drop the keys, then let the next request set its own.
func reuseForAnotherRequest(c *gin.Context) {
	c.Keys = nil
	c.Set("username", "bob@example.com")
	c.Set("user_id", int64(99))
}

// requireOnlyOwnerAudited waits for the background answer write to be audited
// and then checks the actor of every audited statement.
func requireOnlyOwnerAudited(t *testing.T, quiet *gorm.DB) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var settled int64
		quiet.Table("sql_operation_logs").
			Where("operation_type = ? AND table_name = ? AND sql_content LIKE ?",
				"UPDATE", "question_agent_logs", "%answer%").
			Count(&settled)
		if settled > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background answer write was never audited")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // trailing audit inserts are asynchronous
	var actors []struct {
		UserID     int64
		UserEmail  string
		Statements int
	}
	quiet.Raw(`SELECT user_id, user_email, COUNT(*) AS statements FROM sql_operation_logs
		GROUP BY user_id, user_email ORDER BY user_id`).Scan(&actors)
	if len(actors) != 1 || actors[0].UserID != auditOwnerID || actors[0].UserEmail != auditOwner {
		t.Fatalf("audited actors = %+v, want only %s (%d)", actors, auditOwner, auditOwnerID)
	}
}

func TestAutonomousExpertBackgroundSQLIsAuditedAsRequester(t *testing.T) {
	gdb := setupExpertTestDB(t)
	release := make(chan struct{})
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/query/route" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		<-release // Bot answers long after the HTTP request has ended
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"run-audit","run_id":"run-audit","object":"agent.run","agent":"knowledge","status":"running","task_ids":[],"result":{}}`))
	}))
	t.Cleanup(bot.Close)
	rxBot.BotConfig = &rxBot.Config{BaseURL: bot.URL, ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = nil })
	svc := NewService()
	// A running answer is then recovered by a second background goroutine, so
	// this covers the nested hand-off as well.
	svc.runStream = &fakeRunStream{body: "event: RunStarted\ndata: {\"type\":\"RunStarted\",\"run_id\":\"run-audit\"}\n\n" +
		"event: TextMessageContent\ndata: {\"type\":\"TextMessageContent\",\"delta\":\"routed\"}\n\n" +
		"event: RunFinished\ndata: {\"type\":\"RunFinished\",\"run_id\":\"run-audit\"}\n\n"}
	quiet := auditSQL(t, gdb)

	request := requestFrom(auditOwner, auditOwnerID)
	out, err := svc.Query(request, auditOwner, QueryInput{
		Query: "route me", Mode: "expert", Surface: QuerySurfaceChat,
	})
	if err != nil || out == nil || out.Id <= 0 {
		t.Fatalf("Query = %#v, error = %v", out, err)
	}
	reuseForAnotherRequest(request)
	close(release)

	row := waitForQuestionRowTerminal(t, quiet, out.Id)
	if row.Status != "SUCCEEDED" {
		t.Fatalf("settled row = %#v", row)
	}
	requireOnlyOwnerAudited(t, quiet)
}

// gatedRunStream delivers RunStarted at once and the rest only after release,
// so the resuming browser can leave while the run is still in flight.
type gatedRunStream struct{ release chan struct{} }

func (g gatedRunStream) RunStreamWithMeta(
	_ context.Context,
	_ string,
	_ int64,
) (io.ReadCloser, rxBot.ResponseMeta, error) {
	reader, writer := io.Pipe()
	go func() {
		_, _ = io.WriteString(writer, "event: RunStarted\ndata: {\"type\":\"RunStarted\",\"run_id\":\"run-resume\"}\n\n")
		<-g.release
		_, _ = io.WriteString(writer, "event: TextMessageContent\ndata: {\"type\":\"TextMessageContent\",\"message_id\":\"m\",\"delta\":\"recovered\"}\n\n"+
			"event: RunFinished\ndata: {\"type\":\"RunFinished\",\"run_id\":\"run-resume\"}\n\n")
		_ = writer.Close()
	}()
	return reader, rxBot.ResponseMeta{}, nil
}

func TestResumedStreamBackgroundSQLIsAuditedAsRequester(t *testing.T) {
	gdb := setupStreamTestDB(t)
	row := model.QuestionAgentLog{
		DialogueId: "dlg-audit", UserName: auditOwner, Query: "q",
		ToolName: "ChatAgent", Status: "RUNNING", Mode: "instant", BotRunId: "run-resume",
	}
	if err := gdb.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	svc := streamCapableService()
	svc.runStream = gatedRunStream{release: release}
	quiet := auditSQL(t, gdb)

	request := requestFrom(auditOwner, auditOwnerID)
	if err := svc.ResumeQuestionStream(request, auditOwner, row.DialogueId, row.Id, 0,
		func(StreamFrame) error { return errors.New("browser left") },
	); err != nil {
		t.Fatalf("ResumeQuestionStream: %v", err)
	}
	reuseForAnotherRequest(request)
	close(release)

	settled := waitForQuestionRowTerminal(t, quiet, row.Id)
	if settled.Status != "SUCCEEDED" {
		t.Fatalf("settled row = %#v", settled)
	}
	requireOnlyOwnerAudited(t, quiet)
}
