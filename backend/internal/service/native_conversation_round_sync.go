package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	NativeConversationMutationMaxBytes = 512 << 10
	NativeConversationReplayMaxBytes   = 192 << 10
)

type NativeConversationTurn struct {
	ID                   string                       `json:"id"`
	ParentTurnID         string                       `json:"parent_turn_id,omitempty"`
	ReplaceTurnID        string                       `json:"replace_turn_id,omitempty"`
	Status               string                       `json:"status"`
	Messages             []NativeConversationMessage  `json:"messages"`
	Policy               *NativeConversationPolicy    `json:"policy,omitempty"`
	ContextVersion       string                       `json:"context_version,omitempty"`
	Context              *NativeConversationReplay    `json:"context,omitempty"`
	Tools                []NativeConversationTool     `json:"tools,omitempty"`
	Citations            []NativeConversationCitation `json:"citations,omitempty"`
	Files                []NativeConversationFile     `json:"files,omitempty"`
	AttachmentVersionIDs []string                     `json:"attachment_version_ids,omitempty"`
	OutputVersionIDs     []string                     `json:"output_version_ids,omitempty"`
	DurationMS           *int64                       `json:"duration_ms,omitempty"`
	ModelOperationIDs    []string                     `json:"model_operation_ids,omitempty"`
	RemoteOperationIDs   []string                     `json:"remote_operation_ids,omitempty"`
	Plan                 []NativeConversationPlanItem `json:"plan,omitempty"`
	ErrorSummary         string                       `json:"error_summary,omitempty"`
}

type NativeConversationPlanItem struct {
	Description string `json:"description"`
	Status      string `json:"status"`
}

type NativeConversationPolicy struct {
	Model     string `json:"model"`
	Reasoning string `json:"reasoning"`
	WebSearch bool   `json:"web_search"`
}

type NativeConversationTool struct {
	ID                  string                       `json:"id,omitempty"`
	BatchID             string                       `json:"batch_id,omitempty"`
	Name                string                       `json:"name"`
	ToolName            string                       `json:"tool_name,omitempty"`
	State               string                       `json:"state"`
	Title               string                       `json:"title,omitempty"`
	Preview             string                       `json:"preview,omitempty"`
	InputSummary        string                       `json:"input_summary,omitempty"`
	ParametersSummary   string                       `json:"parameters_summary,omitempty"`
	ResultSummary       string                       `json:"result_summary,omitempty"`
	Sources             []NativeConversationCitation `json:"sources,omitempty"`
	DurationMS          *int64                       `json:"duration_ms,omitempty"`
	AfterMessageID      string                       `json:"after_message_id,omitempty"`
	GeneratedVersionID  string                       `json:"generated_version_id,omitempty"`
	DeliveredVersionIDs []string                     `json:"delivered_version_ids,omitempty"`
}

type NativeConversationReplay struct {
	Version   int                               `json:"v"`
	Messages  []NativeConversationReplayMessage `json:"messages,omitempty"`
	Context   NativeConversationReplayContext   `json:"context"`
	Projected bool                              `json:"projected,omitempty"`
}

type NativeConversationReplayContext struct {
	Version            int                               `json:"version"`
	FromTurnID         string                            `json:"fromTurnId,omitempty"`
	Summary            string                            `json:"summary,omitempty"`
	UnsignedBefore     *NativeConversationReplayBoundary `json:"unsignedBefore,omitempty"`
	PrunedBeforeTurnID string                            `json:"prunedBeforeTurnId,omitempty"`
}

type NativeConversationReplayBoundary struct {
	TurnID string `json:"turnId"`
	Offset *int   `json:"offset"`
}

type NativeConversationReplayMessage struct {
	Role                  string          `json:"role"`
	Timestamp             int64           `json:"timestamp"`
	Content               json.RawMessage `json:"content"`
	API                   string          `json:"api,omitempty"`
	Provider              string          `json:"provider,omitempty"`
	Model                 string          `json:"model,omitempty"`
	StopReason            string          `json:"stopReason,omitempty"`
	ProviderThinkingLevel string          `json:"providerThinkingLevel,omitempty"`
	ToolCallID            string          `json:"toolCallId,omitempty"`
	ToolName              string          `json:"toolName,omitempty"`
	IsError               *bool           `json:"isError,omitempty"`
	DurationMS            *int64          `json:"durationMs,omitempty"`
}

type nativeReplayPart struct {
	Type              string  `json:"type"`
	Text              *string `json:"text,omitempty"`
	TextSignature     string  `json:"textSignature,omitempty"`
	Thinking          *string `json:"thinking,omitempty"`
	ThinkingSignature string  `json:"thinkingSignature,omitempty"`
	ID                string  `json:"id,omitempty"`
	Name              string  `json:"name,omitempty"`
	Arguments         string  `json:"arguments,omitempty"`
	Namespace         string  `json:"namespace,omitempty"`
}

type NativeConversationAppend struct {
	OperationID        string                 `json:"operation_id"`
	BaseRevision       int64                  `json:"base_revision"`
	BaseHead           string                 `json:"base_head,omitempty"`
	BaseContextVersion string                 `json:"base_context_version,omitempty"`
	Title              string                 `json:"title,omitempty"`
	Turn               NativeConversationTurn `json:"turn"`
}

type NativeConversationRename struct {
	OperationID  string `json:"operation_id"`
	BaseRevision int64  `json:"base_revision"`
	Title        string `json:"title"`
}

type NativeConversationMutation struct {
	Conversation NativeConversationRecord `json:"conversation"`
	Revision     int64                    `json:"revision"`
	TurnID       string                   `json:"turn_id,omitempty"`
	Branched     bool                     `json:"branched"`
	Files        []NativeConversationFile `json:"files,omitempty"`
}

type NativeConversationChange struct {
	Revision int64                    `json:"revision"`
	Kind     string                   `json:"kind"`
	TurnID   string                   `json:"turn_id,omitempty"`
	Turn     *NativeConversationTurn  `json:"turn,omitempty"`
	Title    string                   `json:"title,omitempty"`
	Files    []NativeConversationFile `json:"files,omitempty"`
}

type NativeConversationChangeQuery struct {
	After   int64
	Before  int64
	Through int64
	Tail    bool
	Limit   int
}

type NativeConversationChanges struct {
	Conversation   NativeConversationRecord    `json:"conversation"`
	Changes        []NativeConversationChange  `json:"changes"`
	NextAfter      int64                       `json:"next_after_revision,omitempty"`
	PreviousBefore int64                       `json:"previous_before_revision,omitempty"`
	LegacySnapshot *NativeConversationSnapshot `json:"legacy_snapshot,omitempty"`
}

type nativeConversationRoundRepository interface {
	GetNativeConversationSummary(context.Context, int64, string) (NativeConversationRecord, error)
	NativeConversationChanges(context.Context, int64, string, NativeConversationChangeQuery) (NativeConversationChanges, error)
	AppendNativeConversationTurn(context.Context, int64, string, NativeConversationAppend) (NativeConversationMutation, bool, error)
	RenameNativeConversation(context.Context, int64, string, NativeConversationRename) (NativeConversationMutation, bool, error)
}

func (s *NativeConversationSyncService) Summary(ctx context.Context, userID int64, id string) (NativeConversationRecord, error) {
	if repo, ok := s.repo.(nativeConversationRoundRepository); ok {
		return repo.GetNativeConversationSummary(ctx, userID, id)
	}
	return NativeConversationRecord{}, ErrNativeConversationInvalid
}

func (s *NativeConversationSyncService) Changes(ctx context.Context, userID int64, id string, query NativeConversationChangeQuery) (NativeConversationChanges, error) {
	repo, ok := s.repo.(nativeConversationRoundRepository)
	if !ok || query.After < 0 || query.Before < 0 || query.Through < 0 || query.Limit < 1 || query.Limit > 50 ||
		(query.After != 0 && (query.Before != 0 || query.Tail)) {
		return NativeConversationChanges{}, ErrNativeConversationInvalid
	}
	return repo.NativeConversationChanges(ctx, userID, id, query)
}

func (s *NativeConversationSyncService) Append(ctx context.Context, userID int64, id string, input NativeConversationAppend) (NativeConversationMutation, bool, error) {
	repo, ok := s.repo.(nativeConversationRoundRepository)
	if !ok || !validNativeConversationUUID(input.OperationID) || input.BaseRevision < 0 ||
		!optionalNativeUUID(input.BaseHead) || !nativeEpoch.MatchString(input.BaseContextVersion) ||
		(input.Title != "" && !validNativeTitle(input.Title)) || !validNativeTurn(input.Turn) {
		return NativeConversationMutation{}, false, ErrNativeConversationInvalid
	}
	return repo.AppendNativeConversationTurn(ctx, userID, id, input)
}

func (s *NativeConversationSyncService) Rename(ctx context.Context, userID int64, id string, input NativeConversationRename) (NativeConversationMutation, bool, error) {
	repo, ok := s.repo.(nativeConversationRoundRepository)
	if !ok || !validNativeConversationUUID(input.OperationID) || input.BaseRevision < 1 || !validNativeTitle(input.Title) {
		return NativeConversationMutation{}, false, ErrNativeConversationInvalid
	}
	input.Title = strings.TrimSpace(input.Title)
	return repo.RenameNativeConversation(ctx, userID, id, input)
}

var (
	nativeEpoch    = regexp.MustCompile(`^[A-Za-z0-9._:-]{0,96}$`)
	nativeToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{0,64}$`)
)

func validNativeTitle(title string) bool {
	return validNativeText(title, 800) && strings.TrimSpace(title) != "" && utf8.RuneCountInString(title) <= 200
}

func validNativeText(value string, maxBytes int) bool {
	return len(value) <= maxBytes && utf8.ValidString(value) && !strings.ContainsRune(value, '\x00')
}

func optionalNativeUUID(value string) bool {
	return value == "" || validNativeConversationUUID(value)
}

func validNativeTurn(turn NativeConversationTurn) bool {
	if !validNativeConversationUUID(turn.ID) || !optionalNativeUUID(turn.ParentTurnID) || !optionalNativeUUID(turn.ReplaceTurnID) ||
		turn.ID == turn.ParentTurnID || turn.ID == turn.ReplaceTurnID || !nativeEpoch.MatchString(turn.ContextVersion) ||
		len(turn.Messages) == 0 || len(turn.Messages) > 64 || len(turn.Files) > 64 || len(turn.Tools) > 128 || len(turn.Citations) > 100 ||
		len(turn.Plan) > 16 || !validNativeText(turn.ErrorSummary, 512) ||
		!validNativeOperationIDs(turn.ModelOperationIDs) || !validNativeOperationIDs(turn.RemoteOperationIDs) ||
		!validNativeOperationIDs(turn.AttachmentVersionIDs) || !validNativeOperationIDs(turn.OutputVersionIDs) || !validNativeDuration(turn.DurationMS) {
		return false
	}
	activePlanItems := 0
	for _, item := range turn.Plan {
		if !validNativeText(item.Description, 350) {
			return false
		}
		switch item.Status {
		case "pending", "completed":
		case "in_progress":
			activePlanItems++
		default:
			return false
		}
	}
	if activePlanItems > 1 {
		return false
	}
	switch turn.Status {
	case "completed", "partial", "stopped", "failed":
	default:
		return false
	}
	if turn.Messages[0].Role != "user" || (turn.Policy != nil &&
		(turn.Policy.Model == "" || !validNativeText(turn.Policy.Model, 256) || !validNativeText(turn.Policy.Reasoning, 32))) {
		return false
	}
	messageRoles := make(map[string]string, len(turn.Messages))
	for _, m := range turn.Messages {
		if m.ID == "" || messageRoles[m.ID] != "" || !validNativeText(m.ID, 128) || !validNativeText(m.Text, 128<<10) ||
			m.TurnID != turn.ID || m.CreatedAt.IsZero() || (m.Role != "user" && m.Role != "assistant") || !validNativeText(m.Model, 256) {
			return false
		}
		messageRoles[m.ID] = m.Role
	}
	fileIDs := make(map[string]bool, len(turn.Files))
	for _, f := range turn.Files {
		if fileIDs[f.VersionID] || !validNativeRoundFile(f) {
			return false
		}
		fileIDs[f.VersionID] = true
	}
	if !validNativeCitations(turn.Citations) {
		return false
	}
	for _, tool := range turn.Tools {
		if tool.Name == "" || !validNativeText(tool.Name, 128) || !validNativeText(tool.ID, 256) || !validNativeText(tool.Title, 500) ||
			!nativeEpoch.MatchString(tool.BatchID) || !nativeToolName.MatchString(tool.ToolName) ||
			!validNativeText(tool.InputSummary, 1536) || !validNativeText(tool.ParametersSummary, 1536) || !validNativeText(tool.ResultSummary, 1536) ||
			!validNativeText(tool.Preview, 2048) || len(tool.Sources) > 20 || !validNativeCitations(tool.Sources) || !validNativeDuration(tool.DurationMS) ||
			(tool.AfterMessageID != "" && messageRoles[tool.AfterMessageID] != "user") ||
			(tool.GeneratedVersionID != "" && (tool.State != "done" || !fileIDs[tool.GeneratedVersionID] || !slices.Contains(turn.OutputVersionIDs, tool.GeneratedVersionID))) ||
			len(tool.DeliveredVersionIDs) > 16 || !validNativeOperationIDs(tool.DeliveredVersionIDs) {
			return false
		}
		for _, id := range tool.DeliveredVersionIDs {
			if !slices.Contains(turn.OutputVersionIDs, id) {
				return false
			}
		}
		switch tool.State {
		case "done", "failed", "stopped", "pending", "running":
		default:
			return false
		}
	}
	if turn.Context != nil && !validNativeReplay(*turn.Context) {
		return false
	}
	turn.Context = nil
	return fitsNativeJSON(turn, 256<<10)
}

func validNativeRoundFile(file NativeConversationFile) bool {
	if !validNativeConversationUUID(file.VersionID) || strings.TrimSpace(file.Name) == "" || !validNativeText(file.Name, 255) ||
		strings.ContainsAny(file.Name, `/\`) || !validNativeText(file.MIME, 128) ||
		(file.Source != "" && file.Source != "upload" && file.Source != "generated") ||
		!optionalNativeUUID(file.ParentVersionID) || !optionalNativeUUID(file.ParentLocalVersionID) ||
		file.ParentLocalVersionID == file.VersionID || (file.ParentVersionID != "" && file.ParentVersionID == file.CloudVersionID) {
		return false
	}
	switch file.State {
	case "pending", "synced":
		if file.Bytes <= 0 || file.Bytes > OfficeResourceMaxBytes || !validNativeConversationHash(file.SHA256) {
			return false
		}
		if file.State == "synced" {
			return validNativeConversationUUID(file.ResourceID) && validNativeConversationUUID(file.CloudVersionID)
		}
		return file.ResourceID == "" && file.CloudVersionID == ""
	case "local_unavailable":
		return file.ResourceID == "" && file.CloudVersionID == "" && file.SHA256 == "" && file.Bytes == 0
	case "revoked":
		return optionalNativeUUID(file.ResourceID) && file.CloudVersionID == "" && file.SHA256 == "" && file.Bytes == 0
	}
	return false
}

func validNativeCitations(citations []NativeConversationCitation) bool {
	for _, citation := range citations {
		if !validNativeText(citation.Title, 500) || !validNativeText(citation.URL, 2048) || !validNativeText(citation.Snippet, 1440) {
			return false
		}
		if citation.URL == "" {
			continue
		}
		parsed, err := url.Parse(citation.URL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
			return false
		}
	}
	return true
}

func validNativeDuration(duration *int64) bool {
	return duration == nil || (*duration >= 0 && *duration <= 86_400_000)
}

func validNativeOperationIDs(ids []string) bool {
	if len(ids) > 128 {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] || !validNativeConversationUUID(id) {
			return false
		}
		seen[id] = true
	}
	return true
}

func decodeReplayField(data []byte, to any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(to) == nil && decoder.Decode(new(any)) == io.EOF
}

func validNativeReplay(replay NativeConversationReplay) bool {
	if replay.Version != 1 || replay.Context.Version != 1 || !optionalNativeUUID(replay.Context.FromTurnID) ||
		!optionalNativeUUID(replay.Context.PrunedBeforeTurnID) || !validNativeText(replay.Context.Summary, 8192) || len(replay.Messages) > 192 {
		return false
	}
	if boundary := replay.Context.UnsignedBefore; boundary != nil &&
		(!validNativeConversationUUID(boundary.TurnID) || boundary.Offset == nil || *boundary.Offset < 0 || *boundary.Offset > 2048) {
		return false
	}
	if !fitsNativeJSON(replay, NativeConversationReplayMaxBytes) {
		return false
	}
	if len(replay.Messages) > 0 && replay.Messages[0].Role != "user" {
		return false
	}
	pending := map[string]string{}
	seen := map[string]bool{}
	for _, message := range replay.Messages {
		if message.Timestamp <= 0 || !validNativeReplayMessage(message, pending, seen) {
			return false
		}
	}
	return len(pending) == 0
}

func fitsNativeJSON(value any, maxBytes int) bool {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value) == nil && encoded.Len()-1 <= maxBytes
}

func validNativeReplayMessage(message NativeConversationReplayMessage, pending map[string]string, seen map[string]bool) bool {
	hasModel := message.API != "" || message.Provider != "" || message.Model != "" || message.StopReason != "" || message.ProviderThinkingLevel != ""
	hasTool := message.ToolCallID != "" || message.ToolName != "" || message.IsError != nil || message.DurationMS != nil
	content := bytes.TrimSpace(message.Content)
	if len(content) == 0 {
		return false
	}
	if message.Role == "user" && content[0] == '"' {
		var text string
		return len(pending) == 0 && !hasModel && !hasTool && json.Unmarshal(content, &text) == nil && validNativeText(text, 128<<10)
	}
	var parts []nativeReplayPart
	if content[0] != '[' || !decodeReplayField(content, &parts) || len(parts) == 0 || len(parts) > 128 {
		return false
	}
	switch message.Role {
	case "user":
		if len(pending) != 0 || hasModel || hasTool {
			return false
		}
	case "assistant":
		if len(pending) != 0 || hasTool || message.API != "openai-responses" || message.Provider != "openai" ||
			message.Model == "" || !validNativeText(message.Model, 256) || !validNativeText(message.ProviderThinkingLevel, 32) ||
			(message.StopReason != "stop" && message.StopReason != "length" && message.StopReason != "toolUse") {
			return false
		}
	case "toolResult":
		name, exists := pending[message.ToolCallID]
		if hasModel || !exists || name != message.ToolName || message.IsError == nil || !validNativeDuration(message.DurationMS) {
			return false
		}
		delete(pending, message.ToolCallID)
	default:
		return false
	}
	for _, part := range parts {
		if !validNativeReplayPart(part, message.Role, pending, seen) {
			return false
		}
	}
	return message.Role != "assistant" || (message.StopReason == "toolUse") == (len(pending) > 0)
}

func validNativeReplayPart(part nativeReplayPart, role string, pending map[string]string, seen map[string]bool) bool {
	toolFields := part.ID != "" || part.Name != "" || part.Arguments != "" || part.Namespace != ""
	thinkingFields := part.Thinking != nil || part.ThinkingSignature != ""
	switch part.Type {
	case "text":
		return !toolFields && !thinkingFields && part.Text != nil && validNativeText(*part.Text, 128<<10) &&
			(part.TextSignature == "" || (role == "assistant" && validNativeText(part.TextSignature, 8192)))
	case "thinking":
		return role == "assistant" && !toolFields && part.Text == nil && part.TextSignature == "" && part.Thinking != nil && *part.Thinking == "" && validNativeReasoningSignature(part.ThinkingSignature)
	case "toolCall":
		if role != "assistant" || thinkingFields || part.Text != nil || part.TextSignature != "" || part.ID == "" || seen[part.ID] ||
			part.Name == "" || !validNativeText(part.ID, 256) || !validNativeText(part.Name, 128) || !validNativeText(part.Namespace, 128) ||
			!validNativeText(part.Arguments, 128<<10) || !strings.HasPrefix(part.Arguments, "{") || !json.Valid([]byte(part.Arguments)) {
			return false
		}
		seen[part.ID], pending[part.ID] = true, part.Name
		return true
	}
	return false
}

func validNativeReasoningSignature(signature string) bool {
	var serverItem struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Status    string `json:"status,omitempty"`
		Encrypted string `json:"encrypted_content,omitempty"`
		Summary   []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"summary"`
	}
	if !validNativeText(signature, 128<<10) || !decodeReplayField([]byte(signature), &serverItem) ||
		serverItem.Type != "reasoning" || serverItem.ID == "" || !validNativeText(serverItem.ID, 256) ||
		!validNativeText(serverItem.Status, 32) || !validNativeText(serverItem.Encrypted, 128<<10) || len(serverItem.Summary) > 64 {
		return false
	}
	for _, part := range serverItem.Summary {
		if part.Type != "summary_text" || !validNativeText(part.Text, 16<<10) {
			return false
		}
	}
	return true
}
