package clash

import "context"

// Status describes the read-only state of the local Clash/Mihomo core.
type Status struct {
	Online bool   `json:"online"`
	PID    int    `json:"pid,omitempty"`
	Mode   string `json:"mode,omitempty"`
	TUN    bool   `json:"tun,omitempty"`
}

// SharedFiles holds the active Clash Verge profile metadata and extension script.
type SharedFiles struct {
	UID         string
	ScriptPath  string
	ScriptBytes []byte
	RuntimeYAML string
	CorePath    string
}

// ProbeResult is the outcome of a manual exit probe against a local port.
type ProbeResult struct {
	MS     int64  `json:"ms"`
	IP     string `json:"ip,omitempty"`
	Region string `json:"region,omitempty"`
}

// Controller abstracts the local Clash/Mihomo control channel for unit testing.
// Environment holds external ports and non-managed profile proxy groups read from Clash runtime YAML.
type Environment struct {
	ExternalPorts []int    `json:"externalPorts,omitempty"`
	Groups        []string `json:"groups,omitempty"`
}

// ConnectionInfo describes an active connection reported by Mihomo /connections.
type ConnectionInfo struct {
	ID       string   `json:"id"`
	Host     string   `json:"host"`
	Process  string   `json:"process"`
	Inbound  string   `json:"inbound"`
	Port     int      `json:"port"`
	Rule     string   `json:"rule"`
	Payload  string   `json:"payload"`
	Chains   []string `json:"chains"`
	Upload   int64    `json:"upload"`
	Download int64    `json:"download"`
	Start    string   `json:"start"`
}

// PortProbeResult holds a single port check outcome in CheckAllPorts.
type PortProbeResult struct {
	Port   int    `json:"port"`
	OK     bool   `json:"ok"`
	MS     int64  `json:"ms"`
	IP     string `json:"ip,omitempty"`
	Region string `json:"region,omitempty"`
	Error  string `json:"error,omitempty"`
}

// DelayItem holds a single node latency result in BatchDelay.
type DelayItem struct {
	Alias string `json:"alias"`
	Node  string `json:"node"`
	Delay int    `json:"delay"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type Controller interface {
	Connections(ctx context.Context) ([]ConnectionInfo, error)
	CloseConnection(ctx context.Context, id string) error
	Inspect() Environment
	MainPID() (int, error)
	Status() Status
	ActiveGroups(ctx context.Context) (map[string]string, error)
	SelectGroup(ctx context.Context, target, alias string) error
	Reload(ctx context.Context, yamlText string) error
	Delay(ctx context.Context, alias, testURL string) (int, error)
	CorePath() string
}

// Guard represents an exclusive cross-process write lock.
type Guard interface {
	Release()
}
