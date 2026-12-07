package service

import (
	"context"
	"time"
)

type OfficeAdminFilter struct {
	Page, PageSize, Days int
	UserID               int64
	Execution            string
	Mode, Status, Model  string
}
type OfficeAdminOverview struct {
	Since              time.Time           `json:"since"`
	Until              time.Time           `json:"until"`
	TotalRuns          int64               `json:"total_runs"`
	Completed          int64               `json:"completed"`
	PartiallyCompleted int64               `json:"partially_completed"`
	Failed             int64               `json:"failed"`
	Cancelled          int64               `json:"cancelled"`
	ModelCalls         int64               `json:"model_calls"`
	ModelCostUSD       float64             `json:"model_cost_usd"`
	SearchCalls        int64               `json:"search_calls"`
	SearchCostUSD      float64             `json:"search_cost_usd"`
	InputTokens        int64               `json:"input_tokens"`
	OutputTokens       int64               `json:"output_tokens"`
	TotalCostUSD       float64             `json:"total_cost_usd"`
	UsedBytes          int64               `json:"used_bytes"`
	ResourceCount      int64               `json:"resource_count"`
	OfficeTools        string              `json:"office_tools"`
	OfficeNodes        *OfficeNodeOverview `json:"office_nodes,omitempty"`
}
type OfficeAdminStorageUsage struct {
	UsedBytes     int64 `json:"used_bytes"`
	ResourceCount int64 `json:"resource_count"`
}

// WorkbenchDailyTrendPoint 工作台按日聚合趋势点
type WorkbenchDailyTrendPoint struct {
	Date          string  `json:"date"`
	Conversations int64   `json:"conversations"`
	ModelCalls    int64   `json:"model_calls"`
	FailedCalls   int64   `json:"failed_calls"`
	SearchCalls   int64   `json:"search_calls"`
	Tokens        int64   `json:"tokens"`
	CostUSD       float64 `json:"cost_usd"`
}

// WorkbenchModelStat 工作台模型调用分布项
type WorkbenchModelStat struct {
	Model    string  `json:"model"`
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
	Share    float64 `json:"share"`
}

// WorkbenchAdminStats 工作台管理端真实运营统计概览
type WorkbenchAdminStats struct {
	Days                int                        `json:"days"`
	Since               time.Time                  `json:"since"`
	Until               time.Time                  `json:"until"`
	ActiveUsers         int64                      `json:"active_users"`
	TotalConversations  int64                      `json:"total_conversations"`
	PeriodConversations int64                      `json:"period_conversations"`
	ModelCalls          int64                      `json:"model_calls"`
	ModelSucceeded      int64                      `json:"model_succeeded"`
	ModelFailed         int64                      `json:"model_failed"`
	SearchCalls         int64                      `json:"search_calls"`
	SearchFailed        int64                      `json:"search_failed"`
	InputTokens         int64                      `json:"input_tokens"`
	OutputTokens        int64                      `json:"output_tokens"`
	CacheTokens         int64                      `json:"cache_tokens"`
	TotalTokens         int64                      `json:"total_tokens"`
	TotalCostUSD        float64                    `json:"total_cost_usd"`
	SearchCostUSD       float64                    `json:"search_cost_usd"`
	ResourceCount       int64                      `json:"resource_count"`
	UsedBytes           int64                      `json:"used_bytes"`
	DailyTrend          []WorkbenchDailyTrendPoint `json:"daily_trend"`
	TopModels           []WorkbenchModelStat       `json:"top_models"`
}
type OfficeAdminRun struct {
	OfficeRun
	UserEmail    string  `json:"user_email"`
	UserName     string  `json:"user_name"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}
type OfficeAdminRunPage struct {
	Items    []OfficeAdminRun `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Pages    int64            `json:"pages"`
}
type OfficeCallUsage struct {
	Settled         bool    `json:"settled"`
	InputTokens     int64   `json:"input_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	CacheReadTokens int64   `json:"cache_read_tokens"`
	ActualCost      float64 `json:"actual_cost"`
	DurationMS      *int64  `json:"duration_ms"`
}
type OfficeCallUpstream struct {
	AccountID     int64     `json:"account_id"`
	AccountName   string    `json:"account_name,omitempty"`
	UpstreamModel *string   `json:"upstream_model,omitempty"`
	StatusCode    *int      `json:"status_code,omitempty"`
	Outcome       string    `json:"outcome"`
	RecordedAt    time.Time `json:"recorded_at"`
}
type OfficeCallDetail struct {
	OfficeOperation
	Usage     OfficeCallUsage       `json:"usage"`
	Tool      *WorkbenchToolSummary `json:"tool,omitempty"`
	Upstreams []OfficeCallUpstream  `json:"upstreams,omitempty"`
}
type OfficeAdminRunDetail struct {
	Run        OfficeRun          `json:"run"`
	UserEmail  string             `json:"user_email"`
	UserName   string             `json:"user_name"`
	Operations []OfficeCallDetail `json:"operations"`
}
type OfficeAdminRunMessages struct {
	ConversationTitle   string          `json:"conversation_title"`
	Messages            []OfficeMessage `json:"messages"`
	Runs                []OfficeRun     `json:"runs"`
	HasMore             bool            `json:"has_more"`
	NextBefore          int64           `json:"next_before"`
	SelectedUserMessage *OfficeMessage  `json:"selected_user_message,omitempty"`
}
type OfficeAdminResource struct {
	OfficeResource
	OwnerID   int64  `json:"user_id"`
	UserEmail string `json:"user_email"`
	UserName  string `json:"user_name"`
}
type OfficeAdminResourcePage struct {
	Items    []OfficeAdminResource `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	Pages    int64                 `json:"pages"`
}
type OfficeAdminRepository interface {
	AdminOverview(context.Context, int) (*OfficeAdminOverview, error)
	AdminStorageUsage(context.Context) (OfficeAdminStorageUsage, error)
	AdminWorkbenchStats(context.Context, int) (*WorkbenchAdminStats, error)
	AdminRuns(context.Context, OfficeAdminFilter) (*OfficeAdminRunPage, error)
	AdminRun(context.Context, string) (*OfficeAdminRunDetail, error)
	AdminRunMessages(context.Context, string, int64) (*OfficeAdminRunMessages, error)
	RunUsage(context.Context, int64, string) ([]OfficeCallDetail, error)
	AdminResources(context.Context, OfficeAdminFilter) (*OfficeAdminResourcePage, error)
	AdminResourceOwner(context.Context, string) (int64, error)
	WorkerSeen(context.Context, string, string, *bool) error
}

func (s *OfficeAgentService) AdminRepository() (OfficeAdminRepository, error) {
	r, ok := s.repo.(OfficeAdminRepository)
	if !ok {
		return nil, ErrOfficeDisabled
	}
	return r, nil
}

func (s *OfficeAgentService) AdminOverview(ctx context.Context, days int) (*OfficeAdminOverview, error) {
	repo, err := s.AdminRepository()
	if err != nil {
		return nil, err
	}
	result, err := repo.AdminOverview(ctx, days)
	if err != nil {
		return nil, err
	}
	result.OfficeTools = s.officeToolsReadiness(ctx)
	if nodes, err := s.AdminOfficeNodes(ctx); err == nil && len(nodes) > 0 {
		result.OfficeNodes = summarizeOfficeNodes(nodes)
		if nodeRepo, err := s.officeNodeRepository(); err == nil {
			result.OfficeNodes.Waiting, _ = nodeRepo.CountWaitingOfficeNodes(ctx)
		}
	}
	return result, nil
}

func (s *OfficeAgentService) WorkerSeen(ctx context.Context, id, preset string, ready *bool) error {
	if !officeIdentifier(id, 80) || (preset != "chat" && preset != "office") {
		return ErrOfficeInvalid
	}
	if preset == "chat" {
		// A lightweight worker does not inspect or depend on an executor.
		ready = nil
	}
	r, e := s.AdminRepository()
	if e != nil {
		return e
	}
	return r.WorkerSeen(ctx, id, preset, ready)
}
func (s *OfficeAgentService) AdminResourceAccess(ctx context.Context, version, variant string) (*OfficeResourceAccess, error) {
	r, e := s.AdminRepository()
	if e != nil {
		return nil, e
	}
	owner, e := r.AdminResourceOwner(ctx, version)
	if e != nil {
		return nil, e
	}
	if s.resources == nil {
		return nil, ErrOfficeDisabled
	}
	return s.resources.access(ctx, owner, version, variant, s.LegacyExecutionEnabled(ctx))
}
