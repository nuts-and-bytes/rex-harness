package canvas

import "time"

type NodeRole string

const (
	RoleChief  NodeRole = "chief"
	RoleWorker NodeRole = "worker"
)

type NodeStatus string

const (
	StatusIdle     NodeStatus = "idle"
	StatusRunning  NodeStatus = "running"
	StatusWaiting  NodeStatus = "waiting"
	StatusDone     NodeStatus = "done"
	StatusDetached NodeStatus = "detached"
)

type BotNode struct {
	ID           string     `json:"id"`
	Role         NodeRole   `json:"role"`
	Codename     string     `json:"codename"`       // e.g. CHIEF-01, SCOUT-02, FORGE-03
	Avatar       string     `json:"avatar"`         // "chief", "scout", "forge", "critic", "scribe", "ops"
	Name         string     `json:"name"`           // Role title e.g. 总控官 / 情报侦察 / 工程交付
	Agent        string     `json:"agent"`          // "codex", "grok", "agy"
	Project      string     `json:"project"`        // Active project name
	LoopGoal     string     `json:"loop_goal"`      // Single minimal loop responsibility
	LoopTrigger  string     `json:"loop_trigger"`   // e.g. 常驻调度 / 按需派发 / 定时巡检
	Stage        string     `json:"stage"`          // 接单规划 | 调研取证 | 执行交付 | 验证收尾
	StageIndex   int        `json:"stage_index"`    // 0..3 for horizontal step indicator
	Skills       []string   `json:"skills"`         // Active / invoked skills detected or reported
	Cwd          string     `json:"cwd"`
	RexSession   string     `json:"rex_session,omitempty"`
	RexBlock     string     `json:"rex_block,omitempty"`
	AutoDetected bool       `json:"auto_detected,omitempty"`
	X            float64    `json:"x"`
	Y            float64    `json:"y"`
	Status       NodeStatus `json:"status"`
	LastLine     string     `json:"last_line,omitempty"`
	LastDeltaAt  time.Time  `json:"last_delta_at,omitempty"`
	PulseDir     string     `json:"pulse_dir,omitempty"`
	PulseUntil   time.Time  `json:"pulse_until,omitempty"`
}

type FlowEdge struct {
	ID        string `json:"id"`
	From      string `json:"from"`
	To        string `json:"to"`
	Direction string `json:"direction"` // "down", "up", "idle"
	Active    bool   `json:"active"`
	Label     string `json:"label,omitempty"`
}

type LiveRexPane struct {
	SessionID    string `json:"session_id"`
	SessionLabel string `json:"session_label"`
	BlockID      string `json:"block_id"`
	Label        string `json:"label"`
	Snippet      string `json:"snippet"`
	BoundNodeID  string `json:"bound_node_id,omitempty"`
}

type FlowEvent struct {
	Time string `json:"time"`
	From string `json:"from"`
	To   string `json:"to"`
	Dir  string `json:"dir"` // "down" | "up" | "warn"
	Text string `json:"text"`
}

type CanvasState struct {
	Version int         `json:"version"`
	Title   string      `json:"title"`
	Nodes   []BotNode   `json:"nodes"`
	Edges   []FlowEdge  `json:"edges"`
	Events  []FlowEvent `json:"events,omitempty"`
	Updated time.Time   `json:"updated"`
}
