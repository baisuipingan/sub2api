package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const workbenchExtensionsKey = "hahacode_workbench_extensions_v1"

var (
	ErrWorkbenchExtensionsInvalid = infraerrors.BadRequest("WORKBENCH_EXTENSIONS_INVALID", "Invalid workbench extension policy")
	extensionHostname             = regexp.MustCompile(`^(?:[a-z0-9-]+\.)+[a-z][a-z0-9-]+$`)
	extensionScope                = regexp.MustCompile(`^[a-zA-Z0-9_:./-]{1,128}$`)
	workbenchBuiltinPlugins       = []string{"builtin-html", "builtin-workbook", "builtin-readonly-mcp", "builtin-pi-todo", "builtin-pi-structured-output"}
)

type WorkbenchExtensionPolicy struct {
	AllowImports     bool                      `json:"allow_imports"`
	AllowDirectMCP   bool                      `json:"allow_direct_mcp"`
	DisabledBuiltins []string                  `json:"disabled_builtins"`
	OAuth            *WorkbenchMCPPublicClient `json:"oauth,omitempty"`
}

// An administrator registers a public PKCE client for this specific resource.
type WorkbenchMCPPublicClient struct {
	Name             string `json:"name"`
	Resource         string `json:"resource"`
	Issuer           string `json:"issuer"`
	AuthorizationURL string `json:"authorization_url"`
	TokenURL         string `json:"token_url"`
	ClientID         string `json:"client_id"`
	ReadScope        string `json:"read_scope"`
}

func validWorkbenchExtensionURL(value string) bool {
	target, err := url.Parse(value)
	if err != nil || len(value) > 2048 || target.Scheme != "https" || target.User != nil ||
		target.Host != target.Hostname() || target.RawQuery != "" || target.ForceQuery || strings.Contains(value, "#") {
		return false
	}
	host := strings.ToLower(target.Hostname())
	if !extensionHostname.MatchString(host) {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".lan", ".home", ".test", ".invalid"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

func (policy *WorkbenchExtensionPolicy) validate() error {
	if policy.DisabledBuiltins == nil {
		policy.DisabledBuiltins = []string{}
	}
	seen := make(map[string]bool, len(policy.DisabledBuiltins))
	for _, id := range policy.DisabledBuiltins {
		if seen[id] || !slices.Contains(workbenchBuiltinPlugins, id) {
			return ErrWorkbenchExtensionsInvalid
		}
		seen[id] = true
	}
	if client := policy.OAuth; client != nil {
		if client.Name == "" || client.ClientID == "" || !validWorkbenchLabel(client.Name, 120) ||
			!validWorkbenchLabel(client.ClientID, 256) || !extensionScope.MatchString(client.ReadScope) ||
			!validWorkbenchExtensionURL(client.Resource) || !validWorkbenchExtensionURL(client.Issuer) ||
			!validWorkbenchExtensionURL(client.AuthorizationURL) || !validWorkbenchExtensionURL(client.TokenURL) {
			return ErrWorkbenchExtensionsInvalid
		}
	}
	return nil
}

func (s *SettingService) workbenchExtensions(ctx context.Context) (*WorkbenchExtensionPolicy, error) {
	policy := &WorkbenchExtensionPolicy{AllowImports: true, DisabledBuiltins: []string{}}
	raw, err := s.settingRepo.GetValue(ctx, workbenchExtensionsKey)
	if errors.Is(err, ErrSettingNotFound) || (err == nil && raw == "") {
		return policy, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), policy); err != nil {
		return nil, err
	}
	return policy, policy.validate()
}

func (s *OfficeAgentService) WorkbenchExtensions(ctx context.Context) (*WorkbenchExtensionPolicy, error) {
	if s.settings == nil {
		return nil, ErrWorkbenchInvalid
	}
	return s.settings.workbenchExtensions(ctx)
}

func (s *WorkbenchAdminService) WorkbenchExtensions(ctx context.Context) (*WorkbenchExtensionPolicy, error) {
	return s.settings.workbenchExtensions(ctx)
}

func (s *WorkbenchAdminService) UpdateWorkbenchExtensions(ctx context.Context, policy WorkbenchExtensionPolicy) (*WorkbenchExtensionPolicy, error) {
	if err := policy.validate(); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		return nil, err
	}
	if err := s.settings.settingRepo.Set(ctx, workbenchExtensionsKey, string(encoded)); err != nil {
		return nil, err
	}
	return &policy, nil
}
