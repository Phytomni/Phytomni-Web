package model

// ReliabilityLedgerRecord stores sanitized, owner-free end-to-end submission
// correlation and outcome state across V1 and V2 execution pipelines.
// Raw prompts, query text, answers, headers, cookies, tokens, and PII are
// strictly excluded from this model and table.
type ReliabilityLedgerRecord struct {
	ID                int64  `gorm:"column:id;type:bigint;primaryKey;autoIncrement" json:"-"`
	SubmissionID      string `gorm:"column:submission_id;type:varchar(128);not null;uniqueIndex:uniq_reliability_ledger_submission" json:"submission_id"`
	WebRequestID      string `gorm:"column:web_request_id;type:varchar(128);not null;default:'';index:idx_reliability_ledger_web_request" json:"web_request_id"`
	BotRunID          string `gorm:"column:bot_run_id;type:varchar(128);not null;default:'';index:idx_reliability_ledger_bot_run" json:"bot_run_id"`
	BotRequestID      string `gorm:"column:bot_request_id;type:varchar(128);not null;default:''" json:"bot_request_id"`
	ExecutionID       string `gorm:"column:execution_id;type:varchar(128);not null;default:'';index:idx_reliability_ledger_execution" json:"execution_id"`
	Pipeline          string `gorm:"column:pipeline;type:varchar(16);not null;index:idx_reliability_ledger_pipeline" json:"pipeline"`
	Mode              string `gorm:"column:mode;type:varchar(16);not null;default:''" json:"mode"`
	RequestedTool     string `gorm:"column:requested_tool;type:varchar(64);not null;default:''" json:"requested_tool"`
	SelectedTool      string `gorm:"column:selected_tool;type:varchar(64);not null;default:''" json:"selected_tool"`
	AttemptIndex      int    `gorm:"column:attempt_index;type:int;not null;default:0" json:"attempt_index"`
	Accepted          bool   `gorm:"column:accepted;not null;default:false" json:"accepted"`
	RejectedAtEntry   bool   `gorm:"column:rejected_at_entry;not null;default:false" json:"rejected_at_entry"`
	EntryRejectReason string `gorm:"column:entry_reject_reason;type:varchar(64);not null;default:''" json:"entry_reject_reason"`
	ComputeOutcome    string `gorm:"column:compute_outcome;type:varchar(32);not null;default:'queued'" json:"compute_outcome"`
	DeliveryOutcome   string `gorm:"column:delivery_outcome;type:varchar(32);not null;default:'not_applicable'" json:"delivery_outcome"`
	HumanIntervention string `gorm:"column:human_intervention;type:varchar(32);not null;default:'none'" json:"human_intervention"`
	ErrorCode         string `gorm:"column:error_code;type:varchar(64);not null;default:''" json:"error_code"`
	CutoffTS          string `gorm:"column:cutoff_ts;type:varchar(40);not null;index:idx_reliability_ledger_cutoff" json:"cutoff_ts"`
	CreatedAt         string `gorm:"column:created_at;type:varchar(40);not null" json:"created_at"`
	UpdatedAt         string `gorm:"column:updated_at;type:varchar(40);not null" json:"updated_at"`
}

func (ReliabilityLedgerRecord) TableName() string {
	return "reliability_ledger_records"
}
