package client

// The types below mirror the public OpenAPI spec (pulsenote.eu/openapi.json).
// Only the fields the provider reads are declared. Nullable fields are
// pointers.

// DNSRecord is one record a domain needs published.
type DNSRecord struct {
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	Value    string   `json:"value"`
	Purpose  string   `json:"purpose"`
	Priority *float64 `json:"priority,omitempty"`
}

// Domain is a sending domain.
type Domain struct {
	ID            string      `json:"id"`
	Domain        string      `json:"domain"`
	Region        *string     `json:"region"`
	Status        string      `json:"status"`
	SPFVerified   bool        `json:"spfVerified"`
	DKIMVerified  bool        `json:"dkimVerified"`
	DMARCVerified bool        `json:"dmarcVerified"`
	FromEmail     *string     `json:"fromEmail"`
	FromName      *string     `json:"fromName"`
	IsDefault     bool        `json:"isDefault"`
	VerifiedAt    *string     `json:"verifiedAt"`
	CreatedAt     string      `json:"createdAt"`
	DNSRecords    []DNSRecord `json:"dnsRecords,omitempty"`
}

// DomainDNSRecords is GET /domains/{id}/dns-records.
type DomainDNSRecords struct {
	Domain        string      `json:"domain"`
	Status        string      `json:"status"`
	Records       []DNSRecord `json:"records"`
	SPFVerified   bool        `json:"spfVerified"`
	DKIMVerified  bool        `json:"dkimVerified"`
	DMARCVerified bool        `json:"dmarcVerified"`
}

// Monitor is a Pulsecheck HTTP or heartbeat monitor.
type Monitor struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Type               string  `json:"type"`
	URL                *string `json:"url"`
	PingURL            *string `json:"pingUrl"`
	ExpectedStatus     *int64  `json:"expectedStatus"`
	TimeoutMs          int64   `json:"timeoutMs"`
	IntervalSeconds    int64   `json:"intervalSeconds"`
	GraceSeconds       int64   `json:"graceSeconds"`
	SSLCheck           bool    `json:"sslCheck"`
	Status             string  `json:"status"`
	PausedReason       *string `json:"pausedReason"`
	Region             string  `json:"region"`
	EscalationPolicyID *string `json:"escalationPolicyId"`
	CreatedAt          string  `json:"createdAt"`
}

// AlertChannel is a Pulsecheck alert channel (e-mail list or Slack webhook).
type AlertChannel struct {
	ID              string  `json:"id"`
	Type            string  `json:"type"`
	Name            string  `json:"name"`
	DisplayHint     string  `json:"displayHint"`
	BrokenAt        *string `json:"brokenAt"`
	BrokenReason    *string `json:"brokenReason"`
	LastDeliveredAt *string `json:"lastDeliveredAt"`
	CreatedAt       string  `json:"createdAt"`
}

// EscalationStep is one step of an escalation policy.
type EscalationStep struct {
	AfterMinutes          int64    `json:"afterMinutes"`
	AlertChannelIDs       []string `json:"alertChannelIds"`
	NotifyOwnersAndAdmins bool     `json:"notifyOwnersAndAdmins"`
}

// EscalationPolicy is a Pulsecheck escalation policy.
type EscalationPolicy struct {
	ID                    string           `json:"id"`
	Name                  string           `json:"name"`
	IsDefault             bool             `json:"isDefault"`
	Steps                 []EscalationStep `json:"steps"`
	RepeatLastStepMinutes *int64           `json:"repeatLastStepMinutes"`
	MonitorCount          int64            `json:"monitorCount"`
	CreatedAt             string           `json:"createdAt"`
	UpdatedAt             string           `json:"updatedAt"`
}

// StatusPageMonitor is one monitor shown on a status page.
type StatusPageMonitor struct {
	MonitorID     string `json:"monitorId"`
	DisplayName   string `json:"displayName"`
	Position      int64  `json:"position"`
	MonitorName   string `json:"monitorName,omitempty"`
	MonitorStatus string `json:"monitorStatus,omitempty"`
}

// StatusPageMonitorInput is a monitor in a create/update request.
type StatusPageMonitorInput struct {
	MonitorID   string  `json:"monitorId"`
	DisplayName *string `json:"displayName,omitempty"`
}

// StatusPage is a public status page.
type StatusPage struct {
	ID          string              `json:"id"`
	Slug        string              `json:"slug"`
	Title       string              `json:"title"`
	Description *string             `json:"description"`
	IsPublished bool                `json:"isPublished"`
	PublicURL   string              `json:"publicUrl"`
	Monitors    []StatusPageMonitor `json:"monitors"`
	CreatedAt   string              `json:"createdAt"`
	UpdatedAt   string              `json:"updatedAt"`
}

// Destination is a chat or webhook destination for POST /messages.
type Destination struct {
	ID              string  `json:"id"`
	Type            string  `json:"type"`
	Name            string  `json:"name"`
	DisplayHint     string  `json:"displayHint"`
	BrokenAt        *string `json:"brokenAt"`
	BrokenReason    *string `json:"brokenReason"`
	LastDeliveredAt *string `json:"lastDeliveredAt"`
	CreatedAt       string  `json:"createdAt"`
	// SigningSecret is returned once, by create, for webhook destinations.
	SigningSecret *string `json:"signingSecret,omitempty"`
}

// Template is one locale variant of an e-mail template.
type Template struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	Locale    string  `json:"locale"`
	Subject   *string `json:"subject"`
	Body      string  `json:"body"`
	IsActive  bool    `json:"isActive"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}
