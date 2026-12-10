package superagent

import "time"

type WorkerStatus string

const (
	WorkerQueued   WorkerStatus = "queued"
	WorkerSpawning WorkerStatus = "spawning"
	WorkerRunning  WorkerStatus = "running"
	WorkerWaiting  WorkerStatus = "waiting"
	WorkerDone     WorkerStatus = "done"
	WorkerFailed   WorkerStatus = "failed"
)

type EventKind string

const (
	EventQueued         EventKind = "queued"
	EventSpawned        EventKind = "spawned"
	EventProgress       EventKind = "progress"
	EventDecisionNeeded EventKind = "decision_needed"
	EventCompleted      EventKind = "completed"
	EventFailed         EventKind = "failed"
	EventWatchdogAlert  EventKind = "watchdog_alert"
	EventWorkerIdle     EventKind = "worker_idle"
	EventPeerMessage    EventKind = "peer_message"
)

const (
	MaxPeerRounds           = 3
	MaxActiveWorkers        = 6
	MaxActiveAgyWorkers     = 2
	WorkerStallTimeout      = 8 * time.Minute
	RouterHeartbeatInterval = 90 * time.Second
)

type RouterInfo struct {
	Agent      string    `json:"agent"`
	RexSession string    `json:"rex_session"`
	RexBlock   string    `json:"rex_block"`
	StartedAt  time.Time `json:"started_at"`
}

type WorkerTask struct {
	ID                  string       `json:"id"`
	Codename            string       `json:"codename"`
	Role                string       `json:"role"`
	Agent               string       `json:"agent"` // codex | agy | grok
	Project             string       `json:"project"`
	Task                string       `json:"task"`
	Cwd                 string       `json:"cwd"`
	RexSession          string       `json:"rex_session"`
	RexBlock            string       `json:"rex_block"`
	RexStartedAt        time.Time    `json:"rex_started_at,omitzero"`
	Status              WorkerStatus `json:"status"`
	Stage               string       `json:"stage"`
	Summary             string       `json:"summary,omitempty"`
	DecisionNeeded      string       `json:"decision_needed,omitempty"`
	PeerWith            string       `json:"peer_with,omitempty"`
	DependsOn           []string     `json:"depends_on,omitempty"`
	Artifacts           []string     `json:"artifacts,omitempty"`
	Worktree            bool         `json:"worktree,omitempty"`
	WorktreePath        string       `json:"worktree_path,omitempty"`
	WorktreeBranch      string       `json:"worktree_branch,omitempty"`
	Profile             string       `json:"profile,omitempty"`
	VerifyCmd           string       `json:"verify_cmd,omitempty"`
	TaskID              string       `json:"task_id,omitempty"`
	SteerCount          int          `json:"steer_count,omitempty"`
	RetryCount          int          `json:"retry_count,omitempty"`
	GateBounceCount     int          `json:"gate_bounce_count,omitempty"`
	InjectedRuleIDs     []string     `json:"injected_rule_ids,omitempty"`
	LastMidFlightSig    string       `json:"last_midflight_sig,omitempty"`
	LastMidFlightAt     time.Time    `json:"last_midflight_at,omitempty"`
	CreatedAt           time.Time    `json:"created_at"`
	UpdatedAt           time.Time    `json:"updated_at"`
	SpawnRetryAt        time.Time    `json:"spawn_retry_at,omitzero"`
	WatchdogWarned      bool         `json:"watchdog_warned,omitempty"`
	LastPermPrompt      string       `json:"last_perm_prompt,omitempty"`
	LastOutputHash      string       `json:"last_output_hash,omitempty"`
	LastOutputAt        time.Time    `json:"last_output_at,omitempty"`
	LastCodexIdleNotice string       `json:"last_codex_idle_notice,omitempty"`
	StallWarned         bool         `json:"stall_warned,omitempty"`
	SlowWarned          bool         `json:"slow_warned,omitempty"`
}

type PeerMessage struct {
	Time    time.Time `json:"time"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Round   int       `json:"round"`
	Message string    `json:"message"`
}

type PeerLink struct {
	PairKey   string        `json:"pair_key"`
	MemberA   string        `json:"member_a"`
	MemberB   string        `json:"member_b"`
	Rounds    int           `json:"rounds"`
	MaxRounds int           `json:"max_rounds"`
	Escalated bool          `json:"escalated,omitempty"`
	Messages  []PeerMessage `json:"messages,omitempty"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type BusEvent struct {
	ID                string                 `json:"id"`
	Time              time.Time              `json:"time"`
	WorkerID          string                 `json:"worker_id"`
	Codename          string                 `json:"codename"`
	Kind              EventKind              `json:"kind"`
	Summary           string                 `json:"summary"`
	DeliveredToRouter bool                   `json:"delivered_to_router"`
	RouterDelivery    *RouterDeliveryReceipt `json:"router_delivery,omitempty"`
	RouterPaste       *RouterPasteAttempt    `json:"router_paste,omitempty"`
}

type RouterPasteAttempt struct {
	Time     time.Time `json:"time"`
	RexBlock string    `json:"rex_block"`
}

type RouterDeliveryReceipt struct {
	Time     time.Time `json:"time"`
	RexBlock string    `json:"rex_block"`
	Evidence string    `json:"evidence"`
}

type State struct {
	Version         int              `json:"version"`
	Revision        int64            `json:"revision,omitempty"`
	RunID           string           `json:"run_id,omitempty"`
	Router          RouterInfo       `json:"router"`
	Supervisor      SupervisorStatus `json:"supervisor,omitempty"`
	Workers         []WorkerTask     `json:"workers"`
	PeerLinks       []PeerLink       `json:"peer_links,omitempty"`
	Events          []BusEvent       `json:"events"`
	LastHeartbeatAt time.Time        `json:"last_heartbeat_at,omitempty"`
	Updated         time.Time        `json:"updated"`
}
