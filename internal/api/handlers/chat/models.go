package chat

import (
	"time"

	chatservice "github.com/FlameInTheDark/folio/internal/chat"
)

type RequestScope struct {
	FolderID string `json:"folder_id,omitempty" example:"7284105190000001024"`
	FileID   string `json:"file_id,omitempty" example:"7284105190000001024"`
}

type RequestHistoryTurn struct {
	Mode      string         `json:"mode,omitempty" enums:"files,chat"`
	Question  string         `json:"question,omitempty"`
	Answer    string         `json:"answer,omitempty"`
	Results   []FileSnapshot `json:"results,omitempty"`
	Citations []FileSnapshot `json:"citations,omitempty"`
}

type RequestMessage struct {
	ConversationID string               `json:"conversation_id,omitempty" example:"7284105190000001024"`
	Question       string               `json:"question" example:"Summarize this file"`
	Scope          *RequestScope        `json:"scope,omitempty"`
	History        []RequestHistoryTurn `json:"history,omitempty"`
}

type RequestSearch struct {
	ConversationID string        `json:"conversation_id,omitempty" example:"7284105190000001024"`
	Question       string        `json:"question" example:"files about the project plan"`
	Scope          *RequestScope `json:"scope,omitempty"`
}

type RequestRename struct {
	Title string `json:"title" example:"Project plan discussion"`
}

type Scope struct {
	NodeID int64  `json:"node_id,string,omitempty" swaggertype:"string" example:"7284105190000001024"`
	Kind   string `json:"kind,omitempty" enums:"root,folder,file"`
	Name   string `json:"name,omitempty"`
}

type FileSnapshot struct {
	ID          int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name        string    `json:"name"`
	FileType    string    `json:"file_type" example:"pdf"`
	Extension   string    `json:"extension" example:"pdf"`
	MimeType    string    `json:"mime_type" example:"application/pdf"`
	SizeBytes   int64     `json:"size_bytes"`
	IndexStatus string    `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	UploadedAt  time.Time `json:"uploaded_at" swaggertype:"string" format:"date-time"`
	Score       float64   `json:"score,omitempty"`
}

type ToolTrace struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Arguments  map[string]string `json:"arguments,omitempty"`
	Status     string            `json:"status" enums:"ok,error"`
	DurationMS int64             `json:"duration_ms"`
	Error      string            `json:"error,omitempty"`
	Summary    string            `json:"summary,omitempty"`
}

type Usage struct {
	PromptTokens     int   `json:"prompt_tokens,omitempty"`
	CompletionTokens int   `json:"completion_tokens,omitempty"`
	TotalDurationMS  int64 `json:"total_duration_ms,omitempty"`
}

type ChatTurn struct {
	ID             int64          `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	ConversationID int64          `json:"conversation_id,string" swaggertype:"string" example:"7284105190000001024"`
	Ordinal        int            `json:"ordinal"`
	Mode           string         `json:"mode" enums:"files,chat"`
	Question       string         `json:"question"`
	Scope          *Scope         `json:"scope,omitempty"`
	Status         string         `json:"status" enums:"streaming,completed,failed,cancelled"`
	Answer         string         `json:"answer"`
	Error          string         `json:"error,omitempty"`
	Results        []FileSnapshot `json:"results"`
	Citations      []FileSnapshot `json:"citations"`
	ToolCalls      []ToolTrace    `json:"tool_calls"`
	Usage          Usage          `json:"usage"`
	Model          string         `json:"model,omitempty"`
	CreatedAt      time.Time      `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt      time.Time      `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type ChatConversation struct {
	ID           int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Mode         string    `json:"mode" enums:"files,chat"`
	Title        string    `json:"title"`
	LastQuestion string    `json:"last_question,omitempty"`
	TurnCount    int64     `json:"turn_count"`
	CreatedAt    time.Time `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt    time.Time `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type ChatConversationDetail struct {
	Conversation ChatConversation `json:"conversation"`
	Turns        []ChatTurn       `json:"turns"`
}

type ResponseConversations struct {
	Items []ChatConversation `json:"items"`
}

type ResponseChatStatus struct {
	Available               bool   `json:"available"`
	Model                   string `json:"model" example:"ollama/gemma4:e4b"`
	ToolsEnabled            bool   `json:"tools_enabled"`
	SemanticSearchAvailable bool   `json:"semantic_search_available"`
	Reason                  string `json:"reason,omitempty"`
}

func fileSnapshotFromService(file chatservice.FileSnapshot) FileSnapshot {
	return FileSnapshot{
		ID:          file.ID,
		Name:        file.Name,
		FileType:    file.FileType,
		Extension:   file.Extension,
		MimeType:    file.MimeType,
		SizeBytes:   file.SizeBytes,
		IndexStatus: file.IndexStatus,
		UploadedAt:  file.UploadedAt,
		Score:       file.Score,
	}
}

func fileSnapshotsFromService(files []chatservice.FileSnapshot) []FileSnapshot {
	out := make([]FileSnapshot, 0, len(files))
	for _, file := range files {
		out = append(out, fileSnapshotFromService(file))
	}
	return out
}

func turnFromService(turn chatservice.Turn) ChatTurn {
	var scope *Scope
	if turn.Scope != nil {
		scope = &Scope{NodeID: turn.Scope.NodeID, Kind: turn.Scope.Kind, Name: turn.Scope.Name}
	}
	tools := make([]ToolTrace, 0, len(turn.ToolCalls))
	for _, trace := range turn.ToolCalls {
		tools = append(tools, ToolTrace{
			ID:         trace.ID,
			Name:       trace.Name,
			Arguments:  trace.Arguments,
			Status:     trace.Status,
			DurationMS: trace.DurationMS,
			Error:      trace.Error,
			Summary:    trace.Summary,
		})
	}
	return ChatTurn{
		ID:             turn.ID,
		ConversationID: turn.ConversationID,
		Ordinal:        turn.Ordinal,
		Mode:           turn.Mode,
		Question:       turn.Question,
		Scope:          scope,
		Status:         turn.Status,
		Answer:         turn.Answer,
		Error:          turn.Error,
		Results:        fileSnapshotsFromService(turn.Results),
		Citations:      fileSnapshotsFromService(turn.Citations),
		ToolCalls:      tools,
		Usage: Usage{
			PromptTokens:     turn.Usage.PromptTokens,
			CompletionTokens: turn.Usage.CompletionTokens,
			TotalDurationMS:  turn.Usage.TotalDurationMS,
		},
		Model:     turn.Model,
		CreatedAt: turn.CreatedAt,
		UpdatedAt: turn.UpdatedAt,
	}
}

func conversationFromService(conv chatservice.Conversation) ChatConversation {
	return ChatConversation{
		ID:           conv.ID,
		Mode:         conv.Mode,
		Title:        conv.Title,
		LastQuestion: conv.LastQuestion,
		TurnCount:    conv.TurnCount,
		CreatedAt:    conv.CreatedAt,
		UpdatedAt:    conv.UpdatedAt,
	}
}

func conversationDetailFromService(detail chatservice.ConversationDetail) ChatConversationDetail {
	turns := make([]ChatTurn, 0, len(detail.Turns))
	for _, turn := range detail.Turns {
		turns = append(turns, turnFromService(turn))
	}
	return ChatConversationDetail{
		Conversation: conversationFromService(detail.Conversation),
		Turns:        turns,
	}
}

func fileSnapshotsToService(files []FileSnapshot) []chatservice.FileSnapshot {
	out := make([]chatservice.FileSnapshot, 0, len(files))
	for _, file := range files {
		out = append(out, chatservice.FileSnapshot{
			ID:          file.ID,
			Name:        file.Name,
			FileType:    file.FileType,
			Extension:   file.Extension,
			MimeType:    file.MimeType,
			SizeBytes:   file.SizeBytes,
			IndexStatus: file.IndexStatus,
			UploadedAt:  file.UploadedAt,
			Score:       file.Score,
		})
	}
	return out
}
