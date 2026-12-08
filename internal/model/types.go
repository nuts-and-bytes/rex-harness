package model

import "time"

type AgentKind string

const (
	AgentAgy    AgentKind = "agy"
	AgentCodex  AgentKind = "codex"
	AgentClaude AgentKind = "claude" // Reserved for future Claude adapter
)

func (a AgentKind) Badge() string {
	switch a {
	case AgentAgy:
		return "AGY"
	case AgentCodex:
		return "CDX"
	case AgentClaude:
		return "CLD"
	default:
		return string(a)
	}
}

func (a AgentKind) DisplayName() string {
	switch a {
	case AgentAgy:
		return "Antigravity"
	case AgentCodex:
		return "Codex"
	case AgentClaude:
		return "Claude"
	default:
		return string(a)
	}
}

// Conversation is the normalized session record across all CLI agents.
type Conversation struct {
	Key           string    `json:"key"`            // "<agent>:<id>"
	Agent         AgentKind `json:"agent"`
	ID            string    `json:"id"`
	Title         string    `json:"title"`          // Original title from provider
	AutoTitle     string    `json:"auto_title"`     // Auto-formatted MMDD｜类型｜主题
	Alias         string    `json:"alias"`          // User custom alias from HubState
	Cwd           string    `json:"cwd"`            // Working directory if known
	Preview       string    `json:"preview"`        // First user message / short preview
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	Status        string    `json:"status"`         // "active", "idle", etc.
	Size          string    `json:"size"`           // Human-readable size (e.g. "11.1 MB")
	Model         string    `json:"model"`          // Model name if available
	Archived      bool      `json:"archived"`       // Archived in provider or hub
	Pinned        bool      `json:"pinned"`         // Pinned in hub or provider
	FolderID      string    `json:"folder_id"`      // Assigned project folder ID ("" = uncategorized)
	IsScheduled   bool      `json:"is_scheduled"`   // True if automated/cron/schedule task
	ScheduleGroup string    `json:"schedule_group"` // Unified rule title for merging scheduled runs
	LiveBlock     string    `json:"live_block"`     // Rex block_id if currently open in Rex
	LiveSess      string    `json:"live_sess"`      // Rex session_id if currently open in Rex
}

func (c Conversation) DisplayTitle() string {
	if c.Alias != "" {
		return c.Alias
	}
	if c.AutoTitle != "" {
		return c.AutoTitle
	}
	if c.Title != "" {
		return c.Title
	}
	if c.Preview != "" {
		return c.Preview
	}
	return "未命名对话"
}

func (c Conversation) IsLive() bool {
	return c.LiveBlock != ""
}

// Folder is a user-managed folder scoped under a specific programming Agent.
type Folder struct {
	ID         string    `json:"id"`
	Agent      AgentKind `json:"agent"`
	Name       string    `json:"name"`
	DefaultCwd string    `json:"default_cwd,omitempty"`
	Collapsed  bool      `json:"collapsed,omitempty"`
}

// PaneBinding remembers which Rex pane opened a given conversation key.
type PaneBinding struct {
	SessionID string    `json:"session_id"`
	BlockID   string    `json:"block_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// HubState is persisted to ~/.config/rex/hub.json (zero-invasive overlay).
type HubState struct {
	Version     int                    `json:"version"`
	LastAgent   AgentKind              `json:"last_agent,omitempty"`
	Folders     []Folder               `json:"folders"`
	Assignments map[string]string      `json:"assignments"` // convKey -> folderID
	Aliases     map[string]string      `json:"aliases"`     // convKey -> custom title
	Pinned      map[string]bool        `json:"pinned"`      // convKey -> true
	Archived    map[string]bool        `json:"archived"`    // convKey -> true
	Bindings    map[string]PaneBinding `json:"bindings"`    // convKey -> last opened Rex block
	Cache       []Conversation         `json:"cache,omitempty"`
}

// Provider defines the pluggable adapter interface for each CLI agent.
type Provider interface {
	Kind() AgentKind
	Available() bool
	List() ([]Conversation, error)
	ResumeCommand(conv Conversation, fallbackCwd string) (cwd string, args []string)
	NewCommand(cwd string, initialTitle string) (args []string)
	Archive(conv Conversation) error
	Unarchive(conv Conversation) error
	Delete(conv Conversation) error
}
