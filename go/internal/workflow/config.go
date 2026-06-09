package workflow

import "time"

type Config struct {
	Tracker   TrackerConfig
	Polling   PollingConfig
	Workspace WorkspaceConfig
	Hooks     HooksConfig
	Agent     AgentConfig
	Codex     CodexConfig
}
type TrackerConfig struct {
	Kind, Endpoint, APIKey, ProjectSlug          string
	RequiredLabels, ActiveStates, TerminalStates []string
}
type PollingConfig struct{ Interval time.Duration }
type WorkspaceConfig struct{ Root string }
type HooksConfig struct {
	AfterCreate, BeforeRun, AfterRun, BeforeRemove string
	Timeout                                        time.Duration
}
type AgentConfig struct {
	MaxConcurrent, MaxTurns int
	MaxRetryBackoff         time.Duration
	MaxByState              map[string]int
}
type CodexConfig struct {
	Command           string
	ApprovalPolicy    string
	ThreadSandbox     string
	TurnSandboxPolicy map[string]any
	ReadTimeout       time.Duration
	TurnTimeout       time.Duration
	StallTimeout      time.Duration
}

func Defaults() Config {
	return Config{
		Tracker: TrackerConfig{Endpoint: "https://api.linear.app/graphql", ActiveStates: []string{"Todo", "In Progress"}, TerminalStates: []string{"Closed", "Cancelled", "Canceled", "Duplicate", "Done"}},
		Polling: PollingConfig{Interval: 30 * time.Second}, Hooks: HooksConfig{Timeout: 60 * time.Second},
		Agent: AgentConfig{MaxConcurrent: 10, MaxTurns: 20, MaxRetryBackoff: 5 * time.Minute, MaxByState: map[string]int{}},
		Codex: CodexConfig{Command: "codex app-server", ApprovalPolicy: "never", ThreadSandbox: "workspace-write", TurnSandboxPolicy: map[string]any{"type": "workspaceWrite", "networkAccess": false}, ReadTimeout: 5 * time.Second, TurnTimeout: time.Hour, StallTimeout: 5 * time.Minute},
	}
}
