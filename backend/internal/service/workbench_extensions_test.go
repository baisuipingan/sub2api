package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchExtensionPolicyCompatibility(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: make(map[string]string)}
	settings := NewSettingService(repo, nil)
	admin := NewWorkbenchAdminService(settings, nil, nil)
	defaults, err := admin.WorkbenchExtensions(ctx)
	require.NoError(t, err)
	require.True(t, defaults.AllowImports)
	require.False(t, defaults.AllowDirectMCP)
	require.Nil(t, defaults.OAuth)

	client := WorkbenchMCPPublicClient{
		Name: "Read-only docs", Resource: "https://docs.example.com/mcp",
		Issuer: "https://login.example.com", AuthorizationURL: "https://login.example.com/authorize",
		TokenURL: "https://login.example.com/token", ClientID: "docs-browser", ReadScope: "docs:read",
	}
	want := WorkbenchExtensionPolicy{DisabledBuiltins: []string{"builtin-html"}, OAuth: &client}
	_, err = admin.UpdateWorkbenchExtensions(ctx, want)
	require.NoError(t, err)
	fromClient, err := (&OfficeAgentService{settings: settings}).WorkbenchExtensions(ctx)
	require.NoError(t, err)
	require.Equal(t, &want, fromClient)
	require.Empty(t, repo.values[SettingKeyWorkbenchConfig])
}

func TestWorkbenchExtensionPolicyRejectsUnusableClient(t *testing.T) {
	tests := []string{
		"http://docs.example.com/mcp", "https://127.0.0.1/mcp", "https://[::1]/mcp", "https://service.local/mcp",
		"https://login.example.com/token?", "https://login.example.com/token#",
		"https://username@login.example.com/token", "https://login.example.com:9443/token",
	}
	for _, candidate := range tests {
		t.Run(candidate, func(t *testing.T) {
			require.False(t, validWorkbenchExtensionURL(candidate))
		})
	}
	require.True(t, validWorkbenchExtensionURL("https://login.example.com/tenant/oauth/token"))
	policy := &WorkbenchExtensionPolicy{DisabledBuiltins: []string{"builtin-html", "builtin-html"}}
	require.ErrorIs(t, policy.validate(), ErrWorkbenchExtensionsInvalid)
}
