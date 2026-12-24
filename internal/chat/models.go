package chatservice

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrBadRequest           = errors.New("bad request")
	ErrNotFound             = errors.New("conversation not found")
	ErrBusy                 = errors.New("a response is already being generated")
	ErrUnavailable          = errors.New("AI chat is unavailable")
	ErrScopeDenied          = errors.New("scope is not accessible")
	ErrModeMismatch         = errors.New("conversation mode mismatch")
	ErrUnableToSearch       = errors.New("unable to search files")
	ErrSearchUnavailable    = errors.New("AI search is unavailable")
	ErrConfirmationNotFound = errors.New("confirmation not found or expired")
	ErrReferenceUnsupported = errors.New("reference file type is not supported")
	ErrReferenceEmpty       = errors.New("reference file has no embeddable content")
	ErrReferenceInvalid     = errors.New("reference file could not be read")
	ErrReferenceEmbedding   = errors.New("unable to generate embedding for reference file")
)

type ReferenceFile struct {
	Name     string
	MimeType string
	Data     []byte
}

type Scope struct {
	NodeID int64  `json:"node_id,string,omitempty" swaggertype:"string" example:"7284105190000001024"`
	Kind   string `json:"kind,omitempty" enums:"root,folder,file"`
	Name   string `json:"name,omitempty"`
}

type FileSnapshot struct {
	ID               int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name             string    `json:"name"`
	FileType         string    `json:"file_type" example:"pdf"`
	Extension        string    `json:"extension" example:"pdf"`
	MimeType         string    `json:"mime_type" example:"application/pdf"`
	SizeBytes        int64     `json:"size_bytes"`
	IndexStatus      string    `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	UploadedAt       time.Time `json:"uploaded_at" swaggertype:"string" format:"date-time"`
	Score            float64   `json:"score,omitempty"`
	TimestampSeconds *float64  `json:"timestamp_seconds,omitempty"`
}

type ToolConfirmation struct {
	ID      string `json:"id"`
	Status  string `json:"status" enums:"pending,confirmed,cancelled,failed"`
	Kind    string `json:"kind,omitempty" enums:"delete_calendar_event,delete_calendar"`
	Action  string `json:"action,omitempty"`
	Title   string `json:"title,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Message string `json:"message,omitempty"`
}

type ToolTrace struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Arguments    map[string]string `json:"arguments,omitempty"`
	Status       string            `json:"status" enums:"ok,error"`
	DurationMS   int64             `json:"duration_ms"`
	Error        string            `json:"error,omitempty"`
	Summary      string            `json:"summary,omitempty"`
	ResultNote   string            `json:"result_note,omitempty"`
	Confirmation *ToolConfirmation `json:"confirmation,omitempty"`
}

type Usage struct {
	PromptTokens     int   `json:"prompt_tokens,omitempty"`
	CompletionTokens int   `json:"completion_tokens,omitempty"`
	TotalDurationMS  int64 `json:"total_duration_ms,omitempty"`
}

type Turn struct {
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

type Conversation struct {
	ID           int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Mode         string    `json:"mode" enums:"files,chat"`
	Title        string    `json:"title"`
	LastQuestion string    `json:"last_question,omitempty"`
	TurnCount    int64     `json:"turn_count"`
	CreatedAt    time.Time `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt    time.Time `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type ConversationDetail struct {
	Conversation Conversation `json:"conversation"`
	Turns        []Turn       `json:"turns"`
}

type HistoryTurn struct {
	Mode      string         `json:"mode,omitempty"`
	Question  string         `json:"question,omitempty"`
	Answer    string         `json:"answer,omitempty"`
	Results   []FileSnapshot `json:"results,omitempty"`
	Citations []FileSnapshot `json:"citations,omitempty"`
	ToolCalls []ToolTrace    `json:"tool_calls,omitempty"`
}

type Event struct {
	Name string
	Data any
}

type MetaEvent struct {
	ConversationID int64  `json:"conversation_id,string,omitempty"`
	TurnID         int64  `json:"turn_id,string"`
	Title          string `json:"title,omitempty"`
	Mode           string `json:"mode"`
	Persisted      bool   `json:"persisted"`
}

// StatusEvent reports what a run is waiting for: "queued" while other answers
// are being generated, then "thinking".
type StatusEvent struct {
	Stage string `json:"stage" enums:"queued,thinking"`
}

type ToolCallEvent struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments,omitempty"`
	Status    string            `json:"status"`
	Summary   string            `json:"summary,omitempty"`
}

type ToolResultEvent struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Status       string            `json:"status" enums:"ok,error"`
	Summary      string            `json:"summary,omitempty"`
	Confirmation *ToolConfirmation `json:"confirmation,omitempty"`
}

type ConfirmationOutcome struct {
	Confirmation ToolConfirmation `json:"confirmation"`
	Summary      string           `json:"summary,omitempty"`
	ToolStatus   string           `json:"tool_status,omitempty" enums:"ok,error"`
}

type TokenEvent struct {
	Text string `json:"text"`
}

type DoneEvent struct {
	Turn Turn `json:"turn"`
}

type ErrorEvent struct {
	Error string `json:"error"`
}

func (e Event) SSE() (string, error) {
	data, err := json.Marshal(e.Data)
	if err != nil {
		return "", err
	}
	return "event: " + e.Name + "\ndata: " + string(data) + "\n\n", nil
}
