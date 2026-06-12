package store

// Domain models. JSON tags are camelCase to match the frontend contract.
// Nullable columns are read with COALESCE in queries, so plain types are safe:
// an empty string / zero Millis represents "absent".

type Session struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	UserID    string `json:"userId"`
	TokenHash string `json:"-"` // SHA-256 of the cookie token; never serialized
	CSRFToken string `json:"-"` // double-submit CSRF token; sent via its own cookie
	ExpiresAt Millis `json:"expiresAt"`
	CreatedAt Millis `json:"createdAt"`
	UpdatedAt Millis `json:"updatedAt"`
}

type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"` // bcrypt; never serialized
	Role         string `json:"role"`
	IsActive     bool   `json:"isActive"`
	LastLoginAt  Millis `json:"lastLoginAt"`
	CreatedAt    Millis `json:"createdAt"`
	UpdatedAt    Millis `json:"updatedAt"`
}

type Server struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Host          string      `json:"host"`
	Port          int         `json:"port"`
	Environment   string      `json:"environment"`
	Tags          StringSlice `json:"tags"`
	Status        string      `json:"status"`
	LastError     string      `json:"lastError"`
	Driver        string      `json:"driver"`   // mock | ssh
	Username      string      `json:"username"` // ssh login user
	HostKey       string      `json:"-"`        // pinned host key (TOFU); not serialized
	MockOutcome   string      `json:"mockOutcome"`
	MockLatencyMs int         `json:"mockLatencyMs"`
	SSHKeyID      string      `json:"sshKeyId"`
	LastCheckedAt Millis      `json:"lastCheckedAt"`
	CreatedAt     Millis      `json:"createdAt"`
	UpdatedAt     Millis      `json:"updatedAt"`
}

type SSHKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"publicKey"`
	PrivateKey  string `json:"-"` // never serialized; returned only by the audited reveal endpoint
	CreatedAt   Millis `json:"createdAt"`
	UpdatedAt   Millis `json:"updatedAt"`
}

type ResourceDir struct {
	ID        string `json:"id"`
	ServerID  string `json:"serverId"`
	RelPath   string `json:"relPath"`
	Purpose   string `json:"purpose"`
	Status    string `json:"status"`
	LastError string `json:"lastError"`
	CheckedAt Millis `json:"checkedAt"`
	CreatedAt Millis `json:"createdAt"`
	UpdatedAt Millis `json:"updatedAt"`
}

type Repo struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	URL              string `json:"url"`
	FixturePath      string `json:"fixturePath"`
	DefaultBranch    string `json:"defaultBranch"`
	ProjectType      string `json:"projectType"`
	BuildCommand     string `json:"buildCommand"`
	CurrentVersion   string `json:"currentVersion"`
	CurrentHistoryID string `json:"currentHistoryId"`
	ScanStatus       string `json:"scanStatus"`
	WebhookSecret    string `json:"-"` // HMAC secret; never serialized to clients
	CreatedAt        Millis `json:"createdAt"`
	UpdatedAt        Millis `json:"updatedAt"`
}

type ScanResult struct {
	ID           string  `json:"id"`
	RepoID       string  `json:"repoId"`
	JobID        string  `json:"jobId"`
	Status       string  `json:"status"`
	ProjectType  string  `json:"projectType"`
	Branch       string  `json:"branch"`
	CommitSHA    string  `json:"commitSha"`
	CommitMsg    string  `json:"commitMsg"`
	BuildCommand string  `json:"buildCommand"`
	Detected     JSONMap `json:"detected"`
	ErrorReason  string  `json:"errorReason"`
	StartedAt    Millis  `json:"startedAt"`
	FinishedAt   Millis  `json:"finishedAt"`
	CreatedAt    Millis  `json:"createdAt"`
}

type Job struct {
	ID                string `json:"id"`
	Type              string `json:"type"`
	RepoID            string `json:"repoId"`
	ServerID          string `json:"serverId"`
	Environment       string `json:"environment"`
	Status            string `json:"status"`
	Trigger           string `json:"trigger"`
	RequiresApproval  bool   `json:"requiresApproval"`
	ProdConfirmed     bool   `json:"prodConfirmed"`
	TargetVersion     string `json:"targetVersion"`
	RollbackHistoryID string `json:"rollbackHistoryId"`
	CreatedByRole     string `json:"createdByRole"`
	ErrorReason       string `json:"errorReason"`
	CreatedAt         Millis `json:"createdAt"`
	UpdatedAt         Millis `json:"updatedAt"`
	StartedAt         Millis `json:"startedAt"`
	FinishedAt        Millis `json:"finishedAt"`

	// Optionally hydrated by detail queries.
	Steps []JobStep `json:"steps,omitempty"`
}

type JobStep struct {
	ID         int64  `json:"id"`
	JobID      string `json:"jobId"`
	Seq        int    `json:"seq"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	StartedAt  Millis `json:"startedAt"`
	FinishedAt Millis `json:"finishedAt"`
	Error      string `json:"error"`
}

type JobLog struct {
	ID      int64  `json:"id"`
	JobID   string `json:"jobId"`
	Seq     int64  `json:"seq"`
	Ts      Millis `json:"ts"`
	Level   string `json:"level"`
	Step    string `json:"step"`
	Message string `json:"message"`
}

type ReleaseHistory struct {
	ID        string `json:"id"`
	RepoID    string `json:"repoId"`
	ServerID  string `json:"serverId"`
	JobID     string `json:"jobId"`
	Version   string `json:"version"`
	CommitSHA string `json:"commitSha"`
	Status    string `json:"status"`
	IsCurrent bool   `json:"isCurrent"`
	Note      string `json:"note"`
	CreatedAt Millis `json:"createdAt"`
}

type AutoUpdatePolicy struct {
	ID               string `json:"id"`
	RepoID           string `json:"repoId"`
	ServerID         string `json:"serverId"`
	IsEnabled        bool   `json:"isEnabled"`
	RequiresApproval bool   `json:"requiresApproval"`
	Branch           string `json:"branch"`
	LastCommitSHA    string `json:"lastCommitSha"`
	CreatedAt        Millis `json:"createdAt"`
	UpdatedAt        Millis `json:"updatedAt"`
}

type DeployConfig struct {
	ID             string `json:"id"`
	RepoID         string `json:"repoId"`
	ServerID       string `json:"serverId"`
	DeployPath     string `json:"deployPath"`
	RestartCommand string `json:"restartCommand"`
	HealthCheckURL string `json:"healthCheckUrl"`
	KeepReleases   int    `json:"keepReleases"`
	CreatedAt      Millis `json:"createdAt"`
	UpdatedAt      Millis `json:"updatedAt"`
}

type ConfigFile struct {
	ID               string `json:"id"`
	ServerID         string `json:"serverId"`
	RelPath          string `json:"relPath"`
	Format           string `json:"format"`
	CurrentVersionID string `json:"currentVersionId"`
	CreatedAt        Millis `json:"createdAt"`
	UpdatedAt        Millis `json:"updatedAt"`

	// Hydrated by some queries.
	VersionNo int `json:"versionNo,omitempty"`
}

type ConfigVersion struct {
	ID           string      `json:"id"`
	ConfigFileID string      `json:"configFileId"`
	VersionNo    int         `json:"versionNo"`
	Content      string      `json:"content"`
	SecretPaths  StringSlice `json:"secretPaths"`
	AuthorRole   string      `json:"authorRole"`
	Comment      string      `json:"comment"`
	CreatedAt    Millis      `json:"createdAt"`
}

type TerminalSession struct {
	ID        string `json:"id"`
	ServerID  string `json:"serverId"`
	Cwd       string `json:"cwd"`
	CreatedAt Millis `json:"createdAt"`
	UpdatedAt Millis `json:"updatedAt"`
}

type TerminalHistory struct {
	ID        int64  `json:"id"`
	SessionID string `json:"sessionId"`
	ServerID  string `json:"serverId"`
	Seq       int64  `json:"seq"`
	Ts        Millis `json:"ts"`
	Command   string `json:"command"`
	Output    string `json:"output"`
	Blocked   bool   `json:"blocked"`
	Role      string `json:"role"`
}

type AuditEntry struct {
	ID         int64  `json:"id"`
	Ts         Millis `json:"ts"`
	ActorRole  string `json:"actorRole"`
	ActorUser  string `json:"actorUser"`
	SessionID  string `json:"sessionId"`
	Action     string `json:"action"`
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId"`
	Outcome    string `json:"outcome"`
	Reason     string `json:"reason"`
	Before     string `json:"before"`
	After      string `json:"after"`
	RequestID  string `json:"requestId"`
	IP         string `json:"ip"`
	Meta       string `json:"meta"`
}

type AppLog struct {
	ID       int64  `json:"id"`
	Ts       Millis `json:"ts"`
	Level    string `json:"level"`
	Source   string `json:"source"`
	ServerID string `json:"serverId"`
	Message  string `json:"message"`
}
