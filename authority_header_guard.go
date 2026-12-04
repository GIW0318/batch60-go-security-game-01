package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	reasonOK                     = "ok"
	reasonMissingAuthority       = "missing_authority"
	reasonDuplicateAuthority     = "duplicate_authority"
	reasonAuthorityConflict      = "authority_conflict"
	reasonSNINotAllowed          = "sni_not_allowed"
	reasonHostNotAllowed         = "host_not_allowed"
	reasonSNIMismatch            = "sni_mismatch"
	reasonAbsoluteTargetMismatch = "absolute_target_mismatch"
	reasonTargetMalformed        = "target_malformed"

	snapshotKind   = "authority-header-guard"
	snapshotSchema = 1
)

// Errors reported while configuring the authority policy, registering
// connections and restoring snapshots.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrInvalidPolicy      = errors.New("invalid authority policy")
	ErrNotConfigured      = errors.New("authority policy not configured")
	ErrConnectionExists   = errors.New("connection already registered")
	ErrConnectionNotFound = errors.New("connection not found")
	ErrConnectionBudget   = errors.New("connection budget exhausted")
	ErrBadSnapshot        = errors.New("malformed authority guard snapshot")
)

// GuardConfig carries the connection and audit bounds. Non-positive values
// mean no bound.
type GuardConfig struct {
	MaxConnections int
	MaxAuditEvents int
}

// Request is the routing-relevant part of one HTTP/2 request.
type Request struct {
	Authority []string
	Host      []string
	Target    string
}

// Decision is the routing verdict for one request.
type Decision struct {
	Allowed bool
	Host    string
	Reason  string
}

// ConnectionState is the registered TLS state of one connection.
type ConnectionState struct {
	ConnID string
	SNI    string
	Checks int
}

// GuardStats reports guard occupancy and verdict counters.
type GuardStats struct {
	Connections   int
	Allowed       int
	Rejected      int
	PolicyVersion int
}

// AuditEvent records one routing verdict.
type AuditEvent struct {
	Seq           int
	ConnID        string
	Host          string
	Allowed       bool
	Reason        string
	PolicyVersion int
}

type connectionState struct {
	sni    string
	checks int
}

type connectionSnapshot struct {
	ConnID string `json:"conn_id"`
	SNI    string `json:"sni"`
	Checks int    `json:"checks"`
}

type guardSnapshot struct {
	Kind          string               `json:"kind"`
	Schema        int                  `json:"schema"`
	Config        GuardConfig          `json:"config"`
	Policy        []string             `json:"policy"`
	PolicyVersion int                  `json:"policy_version"`
	Connections   []connectionSnapshot `json:"connections"`
	Allowed       int                  `json:"allowed"`
	Rejected      int                  `json:"rejected"`
	LastAuditSeq  int                  `json:"last_audit_seq"`
	Audit         []AuditEvent         `json:"audit"`
}

// AuthorityHeaderGuard validates request authority against the connection SNI
// and the configured virtual host policy.
type AuthorityHeaderGuard struct {
	cfg           GuardConfig
	policy        []string
	policySet     map[string]bool
	policyVersion int
	connections   map[string]*connectionState
	allowed       int
	rejected      int
	nextSeq       int
	audit         []AuditEvent
	mu            sync.Mutex
}

// NewAuthorityHeaderGuard builds an empty guard with the given bounds.
func NewAuthorityHeaderGuard(cfg GuardConfig) *AuthorityHeaderGuard {
	return &AuthorityHeaderGuard{cfg: cfg, connections: make(map[string]*connectionState)}
}

// Config returns the bounds the guard was built with.
func (g *AuthorityHeaderGuard) Config() GuardConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// ConfigurePolicy validates and atomically replaces the allowed virtual host
// set. Successful replacements bump the policy version.
func (g *AuthorityHeaderGuard) ConfigurePolicy(hosts []string) error {
	if len(hosts) == 0 {
		return ErrInvalidPolicy
	}

	normalized := make([]string, 0, len(hosts))
	seen := make(map[string]bool, len(hosts))
	for _, raw := range hosts {
		host, ok := normalizeHost(raw)
		if !ok || seen[host] {
			return ErrInvalidPolicy
		}
		seen[host] = true
		normalized = append(normalized, host)
	}
	sort.Strings(normalized)

	allowed := make(map[string]bool, len(normalized))
	for _, host := range normalized {
		allowed[host] = true
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.policy = normalized
	g.policySet = allowed
	g.policyVersion++
	return nil
}

// PolicyHosts returns the normalized allowed virtual host set in sorted
// order.
func (g *AuthorityHeaderGuard) PolicyHosts() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.policy...)
}

// SetSNI registers one connection and its TLS SNI.
func (g *AuthorityHeaderGuard) SetSNI(connID, sni string) error {
	if strings.TrimSpace(connID) == "" {
		return ErrInvalidRequest
	}
	normalized, ok := normalizeHost(sni)
	if !ok {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.connections[connID]; exists {
		return ErrConnectionExists
	}
	if g.cfg.MaxConnections > 0 && len(g.connections) >= g.cfg.MaxConnections {
		return ErrConnectionBudget
	}
	g.connections[connID] = &connectionState{sni: normalized}
	return nil
}

// CloseConnection removes one registered connection.
func (g *AuthorityHeaderGuard) CloseConnection(connID string) error {
	if strings.TrimSpace(connID) == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.connections[connID]; !exists {
		return ErrConnectionNotFound
	}
	delete(g.connections, connID)
	return nil
}

// LookupConnection returns one registered connection.
func (g *AuthorityHeaderGuard) LookupConnection(connID string) (ConnectionState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, exists := g.connections[connID]
	if !exists {
		return ConnectionState{}, false
	}
	return ConnectionState{ConnID: connID, SNI: conn.sni, Checks: conn.checks}, true
}

// Check validates one request against the connection SNI and the current
// policy.
func (g *AuthorityHeaderGuard) Check(connID string, req Request) (Decision, error) {
	if strings.TrimSpace(connID) == "" {
		return Decision{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	conn, exists := g.connections[connID]
	if !exists {
		return Decision{}, ErrConnectionNotFound
	}
	if g.policyVersion == 0 || g.policySet == nil {
		return Decision{}, ErrNotConfigured
	}

	host, parsed, reason := resolveRequestAuthority(req)
	if reason != "" {
		return g.recordDecision(connID, conn, "", false, reason), nil
	}

	if !g.policySet[conn.sni] {
		return g.recordDecision(connID, conn, host, false, reasonSNINotAllowed), nil
	}
	if !parsed || !g.policySet[host] {
		return g.recordDecision(connID, conn, host, false, reasonHostNotAllowed), nil
	}
	if host != conn.sni {
		return g.recordDecision(connID, conn, host, false, reasonSNIMismatch), nil
	}
	if reason := validateTarget(req.Target, host); reason != "" {
		return g.recordDecision(connID, conn, host, false, reason), nil
	}
	return g.recordDecision(connID, conn, host, true, reasonOK), nil
}

// AuditLog returns the retained audit events in sequence order.
func (g *AuthorityHeaderGuard) AuditLog() []AuditEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]AuditEvent(nil), g.audit...)
}

// Stats reports connections, allowed verdicts, rejected verdicts and the
// policy version.
func (g *AuthorityHeaderGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return GuardStats{
		Connections:   len(g.connections),
		Allowed:       g.allowed,
		Rejected:      g.rejected,
		PolicyVersion: g.policyVersion,
	}
}

// Snapshot exports policy, connections, counters and audit events.
func (g *AuthorityHeaderGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	connections := make([]connectionSnapshot, 0, len(g.connections))
	for connID, conn := range g.connections {
		connections = append(connections, connectionSnapshot{
			ConnID: connID,
			SNI:    conn.sni,
			Checks: conn.checks,
		})
	}
	sort.Slice(connections, func(i, j int) bool {
		return connections[i].ConnID < connections[j].ConnID
	})

	snapshot := guardSnapshot{
		Kind:          snapshotKind,
		Schema:        snapshotSchema,
		Config:        g.cfg,
		Policy:        append([]string(nil), g.policy...),
		PolicyVersion: g.policyVersion,
		Connections:   connections,
		Allowed:       g.allowed,
		Rejected:      g.rejected,
		LastAuditSeq:  g.nextSeq,
		Audit:         append([]AuditEvent(nil), g.audit...),
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *AuthorityHeaderGuard) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot guardSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Kind != snapshotKind || snapshot.Schema != snapshotSchema {
		return ErrBadSnapshot
	}
	if snapshot.PolicyVersion < 0 || snapshot.Allowed < 0 || snapshot.Rejected < 0 || snapshot.LastAuditSeq < 0 {
		return ErrBadSnapshot
	}
	if len(snapshot.Policy) == 0 {
		if snapshot.PolicyVersion != 0 {
			return ErrBadSnapshot
		}
	} else if snapshot.PolicyVersion == 0 {
		return ErrBadSnapshot
	}

	policy := make([]string, 0, len(snapshot.Policy))
	policySet := make(map[string]bool, len(snapshot.Policy))
	for _, raw := range snapshot.Policy {
		host, ok := normalizeHost(raw)
		if !ok || policySet[host] {
			return ErrBadSnapshot
		}
		policySet[host] = true
		policy = append(policy, host)
	}
	sort.Strings(policy)

	if snapshot.Config.MaxConnections > 0 && len(snapshot.Connections) > snapshot.Config.MaxConnections {
		return ErrBadSnapshot
	}
	connections := make(map[string]*connectionState, len(snapshot.Connections))
	for _, conn := range snapshot.Connections {
		if strings.TrimSpace(conn.ConnID) == "" || conn.Checks < 0 {
			return ErrBadSnapshot
		}
		if _, exists := connections[conn.ConnID]; exists {
			return ErrBadSnapshot
		}
		sni, ok := normalizeHost(conn.SNI)
		if !ok {
			return ErrBadSnapshot
		}
		connections[conn.ConnID] = &connectionState{sni: sni, checks: conn.Checks}
	}

	audit := make([]AuditEvent, 0, len(snapshot.Audit))
	lastSeq := 0
	for _, event := range snapshot.Audit {
		if event.Seq <= 0 || event.Seq <= lastSeq || strings.TrimSpace(event.ConnID) == "" || event.PolicyVersion < 0 {
			return ErrBadSnapshot
		}
		lastSeq = event.Seq
		audit = append(audit, event)
	}
	if snapshot.LastAuditSeq < lastSeq {
		return ErrBadSnapshot
	}
	if snapshot.Config.MaxAuditEvents > 0 && len(audit) > snapshot.Config.MaxAuditEvents {
		audit = append([]AuditEvent(nil), audit[len(audit)-snapshot.Config.MaxAuditEvents:]...)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snapshot.Config
	g.policy = policy
	g.policySet = policySet
	g.policyVersion = snapshot.PolicyVersion
	g.connections = connections
	g.allowed = snapshot.Allowed
	g.rejected = snapshot.Rejected
	g.nextSeq = snapshot.LastAuditSeq
	g.audit = audit
	return nil
}

func (g *AuthorityHeaderGuard) recordDecision(connID string, conn *connectionState, host string, allowed bool, reason string) Decision {
	conn.checks++
	if allowed {
		g.allowed++
	} else {
		g.rejected++
	}

	g.nextSeq++
	event := AuditEvent{
		Seq:           g.nextSeq,
		ConnID:        connID,
		Host:          host,
		Allowed:       allowed,
		Reason:        reason,
		PolicyVersion: g.policyVersion,
	}
	g.audit = append(g.audit, event)
	if g.cfg.MaxAuditEvents > 0 && len(g.audit) > g.cfg.MaxAuditEvents {
		keep := g.cfg.MaxAuditEvents
		g.audit = append([]AuditEvent(nil), g.audit[len(g.audit)-keep:]...)
	}

	return Decision{Allowed: allowed, Host: host, Reason: reason}
}

func resolveRequestAuthority(req Request) (string, bool, string) {
	if len(req.Authority) > 1 || len(req.Host) > 1 {
		return "", false, reasonDuplicateAuthority
	}

	authority := ""
	if len(req.Authority) == 1 {
		authority = strings.TrimSpace(req.Authority[0])
	}
	hostHeader := ""
	if len(req.Host) == 1 {
		hostHeader = strings.TrimSpace(req.Host[0])
	}
	if authority == "" && hostHeader == "" {
		return "", false, reasonMissingAuthority
	}

	if authority == "" {
		host, ok := parseAuthorityHost(hostHeader)
		return hostOrRaw(hostHeader, host, ok)
	}
	if hostHeader == "" {
		host, ok := parseAuthorityHost(authority)
		return hostOrRaw(authority, host, ok)
	}

	authorityHost, authorityOK := parseAuthorityHost(authority)
	hostHeaderHost, hostHeaderOK := parseAuthorityHost(hostHeader)
	if authorityOK && hostHeaderOK {
		if authorityHost != hostHeaderHost {
			return "", false, reasonAuthorityConflict
		}
		return authorityHost, true, ""
	}
	if strings.ToLower(authority) != strings.ToLower(hostHeader) {
		return "", false, reasonAuthorityConflict
	}
	return hostOrRaw(authority, authorityHost, authorityOK)
}

func hostOrRaw(raw, parsed string, ok bool) (string, bool, string) {
	if ok {
		return parsed, true, ""
	}
	return strings.ToLower(strings.TrimSpace(raw)), false, ""
}

func parseAuthorityHost(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", false
	}
	if strings.Contains(value, "://") {
		return "", false
	}

	host := value
	if strings.Contains(value, ":") {
		splitHost, port, err := net.SplitHostPort(value)
		if err != nil || !validPort(port) {
			return "", false
		}
		host = splitHost
	}
	host = strings.ToLower(host)
	if !validHostname(host) {
		return "", false
	}
	return host, true
}

func validPort(port string) bool {
	if port == "" {
		return true
	}
	if len(port) > 5 {
		return false
	}
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
	}
	value, err := strconv.Atoi(port)
	return err == nil && value <= 65535
}

func validateTarget(target, host string) string {
	if strings.HasPrefix(target, "/") {
		return ""
	}
	lower := strings.ToLower(target)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		parsed, err := url.Parse(target)
		if err != nil {
			return reasonAbsoluteTargetMismatch
		}
		targetHost := strings.ToLower(parsed.Hostname())
		if targetHost == "" || targetHost != host {
			return reasonAbsoluteTargetMismatch
		}
		return ""
	}
	return reasonTargetMalformed
}

func normalizeHost(raw string) (string, bool) {
	host := strings.ToLower(strings.TrimSpace(raw))
	if !validHostname(host) {
		return "", false
	}
	return host, true
}

func validHostname(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}
