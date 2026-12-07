package models

import "time"

// PersonType constants.
const (
	PersonTypeStudent = "STUDENT"
	PersonTypeParent  = "PARENT"
	PersonTypeGuest   = "GUEST"
)

// Direction constants.
const (
	DirectionAuto = "AUTO"
	DirectionIn   = "IN"
	DirectionOut  = "OUT"
	DirectionBoth = "BOTH"
)

// Status constants.
const (
	StatusAllowed = "ALLOWED"
	StatusDenied  = "DENIED"
)

// RuleScope constants.
const (
	ScopeGlobal = "GLOBAL"
	ScopeClass  = "CLASS"
	ScopePerson = "PERSON"
)

// Role constants matching Keycloak roles.
const (
	RoleAdmin      = "wejscia-admin"
	RoleWychowawca = "wejscia-wychowawca"
	RolePortier    = "wejscia-portier"
)

// TimeWindow represents a single allowed day/time window.
type TimeWindow struct {
	Days      []int  `json:"days"`       // 1=Monday .. 7=Sunday (ISO weekday)
	StartTime string `json:"start_time"` // "HH:MM"
	EndTime   string `json:"end_time"`   // "HH:MM"
	Direction string `json:"direction"`  // "IN", "OUT", "BOTH"
}

type Class struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

type ClassManager struct {
	ID        int64  `json:"id"`
	ClassID   int64  `json:"class_id"`
	UserSub   string `json:"user_sub"`
	UserEmail string `json:"user_email"`
	UserName  string `json:"user_name"`
}

type KnownUser struct {
	Sub       string    `json:"sub"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Roles     string    `json:"roles"`
	LastLogin time.Time `json:"last_login"`
}

type Student struct {
	ID              int64     `json:"id"`
	ClassID         int64     `json:"class_id"`
	ClassName       string    `json:"class_name,omitempty"`
	FirstName       string    `json:"first_name"`
	LastName        string    `json:"last_name"`
	Email           string    `json:"email"`
	QRToken         string    `json:"qr_token"`
	QRActive        bool      `json:"qr_active"`
	CustomRulesJSON string    `json:"custom_rules_json"`
	CreatedAt       time.Time `json:"created_at"`
}

func (s Student) FullName() string {
	return s.FirstName + " " + s.LastName
}

type Parent struct {
	ID              int64     `json:"id"`
	StudentID       int64     `json:"student_id"`
	StudentName     string    `json:"student_name,omitempty"`
	ClassName       string    `json:"class_name,omitempty"`
	ClassID         int64     `json:"class_id,omitempty"`
	FirstName       string    `json:"first_name"`
	LastName        string    `json:"last_name"`
	Relation        string    `json:"relation"`
	Email           string    `json:"email"`
	QRToken         string    `json:"qr_token"`
	QRActive        bool      `json:"qr_active"`
	CustomRulesJSON string    `json:"custom_rules_json"`
	CreatedAt       time.Time `json:"created_at"`
}

func (p Parent) FullName() string {
	return p.FirstName + " " + p.LastName
}

type GuestPass struct {
	ID               int64     `json:"id"`
	Label            string    `json:"label"`
	GuestName        string    `json:"guest_name"`
	QRToken          string    `json:"qr_token"`
	ValidFrom        time.Time `json:"valid_from"`
	ValidUntil       time.Time `json:"valid_until"`
	AllowedHoursJSON string    `json:"allowed_hours_json"`
	Active           bool      `json:"active"`
	CreatedAt        time.Time `json:"created_at"`
}

type AccessRule struct {
	ID          int64  `json:"id"`
	Scope       string `json:"scope"`        // GLOBAL, CLASS, PERSON
	TargetGroup string `json:"target_group"` // STUDENT, PARENT
	ClassID     int64  `json:"class_id"`
	PersonType  string `json:"person_type"`
	PersonID    int64  `json:"person_id"`
	DaysOfWeek  string `json:"days_of_week"` // comma-separated "1,2,3,4,5"
	StartTime   string `json:"start_time"`   // "07:00"
	EndTime     string `json:"end_time"`     // "20:30"
	Direction   string `json:"direction"`    // IN, OUT, BOTH
	Active      bool   `json:"active"`
}

type Terminal struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	Location         string     `json:"location"`
	PairingCode      string     `json:"pairing_code"`
	APIToken         string     `json:"api_token,omitempty"`
	DefaultDirection string     `json:"default_direction"` // AUTO, IN, OUT
	LastSyncAt       *time.Time `json:"last_sync_at"`
	IsOnline         bool       `json:"is_online"`
	PendingCount     int        `json:"pending_count"`
	CreatedAt        time.Time  `json:"created_at"`
}

type AccessLog struct {
	ID         int64     `json:"id"`
	EventUUID  string    `json:"event_uuid"`
	TerminalID int64     `json:"terminal_id"`
	Terminal   string    `json:"terminal_name,omitempty"`
	PersonType string    `json:"person_type"`
	PersonID   int64     `json:"person_id"`
	PersonName string    `json:"person_name"`
	ClassName  string    `json:"class_name"`
	Direction  string    `json:"direction"`
	Status     string    `json:"status"`
	DenyReason string    `json:"deny_reason"`
	ScannedAt  time.Time `json:"scanned_at"`
}

// SyncTokenRecord is a resolved person/guest record sent to terminals in /api/terminal/sync.
type SyncTokenRecord struct {
	QRToken     string       `json:"qr_token"`
	PersonType  string       `json:"person_type"`
	PersonID    int64        `json:"person_id"`
	PersonName  string       `json:"person_name"`
	Relation    string       `json:"relation,omitempty"`
	ClassID     int64        `json:"class_id"`
	ClassName   string       `json:"class_name"`
	Active      bool         `json:"active"`
	ValidFrom          *time.Time   `json:"valid_from,omitempty"`
	ValidUntil         *time.Time   `json:"valid_until,omitempty"`
	LastDirectionToday string       `json:"last_direction_today,omitempty"`
	Rules              []TimeWindow `json:"rules"`
}

// SyncSnapshot is the full payload returned by GET /api/terminal/sync.
type SyncSnapshot struct {
	GeneratedAt      time.Time         `json:"generated_at"`
	TerminalID       int64             `json:"terminal_id"`
	TerminalName     string            `json:"terminal_name"`
	DefaultDirection string            `json:"default_direction"`
	Tokens           []SyncTokenRecord `json:"tokens"`
}

// TerminalLogBatch is sent by the terminal to POST /api/terminal/logs.
type TerminalLogBatch struct {
	PendingCount int         `json:"pending_count"`
	Events       []AccessLog `json:"events"`
}

// ScanDecision is returned by POST /api/local/scan and broadcast over /api/local/events.
type ScanDecision struct {
	EventUUID   string    `json:"event_uuid"`
	QRToken     string    `json:"qr_token"`
	Status      string    `json:"status"`       // ALLOWED or DENIED
	Direction   string    `json:"direction"`    // IN or OUT
	PersonType  string    `json:"person_type"`  // STUDENT, PARENT, GUEST, UNKNOWN
	PersonName  string    `json:"person_name"`
	ClassName   string    `json:"class_name"`
	RoleLabel   string    `json:"role_label"`   // Uczeń, Rodzic (Mama), Gość
	Message     string    `json:"message"`      // e.g. "WEJŚCIE OK", "WYJŚCIE OK", "BRAK DOSTĘPU"
	DenyReason  string    `json:"deny_reason"`  // Polish reason if denied
	ScannedAt   time.Time `json:"scanned_at"`
	Debounced   bool      `json:"debounced,omitempty"`
}

// LocalStatusResponse is returned by GET /api/local/status.
type LocalStatusResponse struct {
	Service          string         `json:"service"`
	Paired           bool           `json:"paired"`
	TerminalName     string         `json:"terminal_name"`
	DirectionMode    string         `json:"direction_mode"`
	Online           bool           `json:"online"`
	LastSyncAt       *time.Time     `json:"last_sync_at"`
	PendingSyncCount int            `json:"pending_sync_count"`
	RecentScans      []ScanDecision `json:"recent_scans"`
}
