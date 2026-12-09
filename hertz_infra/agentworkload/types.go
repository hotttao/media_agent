// Package agentworkload defines the native resource contract shared by deployers
// and resource controllers. It contains no authorization or Session rules.
package agentworkload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const APIVersion = "runtime.media-agent.io/v1alpha1"
const Group = "runtime.media-agent.io"
const WorkspaceLabel = Group + "/workspace-id"
const ConfigLabel = Group + "/config-id"
const EnvironmentLabel = Group + "/environment-id"
const AgentTypeLabel = Group + "/agent-type"
const TargetVersionAnnotation = Group + "/control-version"
const DrainAnnotation = Group + "/drain-operation"
const PendingReplicasAnnotation = Group + "/pending-replicas"
const PendingVersionAnnotation = Group + "/pending-version"

var ErrInvalid = errors.New("invalid native workload specification")
var ErrConflict = errors.New("native resource belongs to another workload")
var id = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)
var name = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,62}$`)

type AFS struct {
	Image             string `json:"image"`
	ControllerAddress string `json:"controllerAddress"`
	StorageClaim      string `json:"storageClaim,omitempty"`
	Port              int32  `json:"port"`
}

type Spec struct {
	AFS              *AFS   `json:"afs,omitempty"`
	SessionExchange  string `json:"sessionExchange,omitempty"`
	MetadataExchange string `json:"metadataExchange,omitempty"`
	Driver           string `json:"driver"`
	Namespace        string `json:"namespace"`
	WorkspaceID      string `json:"workspaceId"`
	AgentConfigID    string `json:"agentConfigId"`
	EnvironmentID    string `json:"environmentId"`
	AgentType        string `json:"agentType"`
	Image            string `json:"image"`
	Replicas         int32  `json:"replicas"`
	Port             int32  `json:"port"`
	ClaimName        string `json:"claimName"`
	StorageClass     string `json:"storageClass"`
	StorageSize      string `json:"storageSize"`
	CPU              string `json:"cpu"`
	Memory           string `json:"memory"`
	GatewayURL       string `json:"gatewayUrl"`
	IdentitySecret   string `json:"identitySecret"`
	SharedSecret     string `json:"sharedSecret"`
}

func Name(environment, workspace string) string {
	sum := sha256.Sum256([]byte(environment + "\x00" + workspace))
	return "agent-" + hex.EncodeToString(sum[:12])
}
func (s Spec) Labels() map[string]string {
	return map[string]string{WorkspaceLabel: s.WorkspaceID, ConfigLabel: s.AgentConfigID, EnvironmentLabel: s.EnvironmentID, AgentTypeLabel: s.AgentType}
}
func (s Spec) Validate() error {
	if s.AFS != nil {
		host, port, e := net.SplitHostPort(s.AFS.ControllerAddress)
		n, numberErr := strconv.Atoi(port)
		if e != nil || numberErr != nil || host == "" || strings.ContainsAny(host, "/ \t\r\n") || n < 1 || n > 65535 || s.AFS.Image == "" || s.AFS.Port < 1 || s.AFS.Port > 65535 || s.AFS.Port == s.Port || s.Driver == "kubernetes" && !name.MatchString(s.AFS.StorageClaim) {
			return ErrInvalid
		}
	}
	u, e := url.Parse(s.GatewayURL)
	if len(s.SessionExchange) > 255 || len(s.MetadataExchange) > 255 || s.Driver != "kubernetes" && s.Driver != "docker" || s.Driver == "kubernetes" && !name.MatchString(s.Namespace) || !id.MatchString(s.WorkspaceID) || !id.MatchString(s.AgentConfigID) || !id.MatchString(s.EnvironmentID) || s.AgentType != "codex" && s.AgentType != "claude-code" && s.AgentType != "goose" || s.Image == "" || s.Replicas < 0 || s.Replicas > 64 || s.Port < 1 || s.Port > 65535 || !name.MatchString(s.ClaimName) || !name.MatchString(s.IdentitySecret) || !name.MatchString(s.SharedSecret) || e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ErrInvalid
	}
	return nil
}
func (s Spec) Object() map[string]any {
	body, _ := json.Marshal(s)
	result := map[string]any{}
	json.Unmarshal(body, &result)
	result["replicas"] = int64(s.Replicas)
	result["port"] = int64(s.Port)
	if s.AFS != nil {
		result["afs"].(map[string]any)["port"] = int64(s.AFS.Port)
	}
	return result
}
func Decode(value any) (Spec, error) {
	body, e := json.Marshal(value)
	if e != nil {
		return Spec{}, ErrInvalid
	}
	var s Spec
	e = json.Unmarshal(body, &s)
	if e != nil {
		return s, ErrInvalid
	}
	return s, s.Validate()
}

// Equal compares the optional runtime extension by value, including across
// independent JSON decodes at the Control/Gateway/native boundaries.
func (s Spec) Equal(other Spec) bool {
	a, b := s.AFS, other.AFS
	s.AFS = nil
	other.AFS = nil
	return s == other && (a == nil && b == nil || a != nil && b != nil && *a == *b)
}
