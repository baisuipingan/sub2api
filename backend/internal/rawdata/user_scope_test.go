package rawdata

import "testing"

func TestCaptureUserScope(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	for i, tc := range []struct {
		name          string
		scope         string
		users         []int64
		user9, user10 bool
	}{
		{"default all", "", nil, true, true},
		{"legacy all ignores stale IDs", UserScopeAll, []int64{9}, true, true},
		{"empty exclusion list", UserScopeExcluded, nil, true, true},
		{"exclude listed", UserScopeExcluded, []int64{9}, false, true},
		{"legacy include listed", UserScopeSelected, []int64{9}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.Version, cfg.UserScope, cfg.UserIDs = int64(i+1), tc.scope, tc.users
			m.Configure(cfg)
			for _, check := range []struct {
				group, user int64
				want        bool
			}{{12, 9, tc.user9}, {12, 10, tc.user10}, {17, 9, false}, {12, 0, false}} {
				ctx := m.Begin(t.Context(), check.group, check.user, "", "gpt-6-astra", "")
				if got := Active(ctx); got != check.want {
					t.Errorf("group %d user %d: got capture %v, want %v", check.group, check.user, got, check.want)
				}
				Finish(ctx)
			}
		})
	}
}

func TestExcludedUserOnExistingWebSocket(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	previous := Default()
	SetDefault(m)
	t.Cleanup(func() { SetDefault(previous) })
	cfg := testConfig()
	cfg.UserScope, cfg.UserIDs = UserScopeExcluded, nil
	m.Configure(cfg)
	socket := SocketScope(t.Context(), 12, 9, "", "")
	if !Active(BeginSocketTurn(socket, "gpt-6-astra")) {
		t.Fatal("expected first turn to be eligible")
	}
	FinishSocketTurn(socket)
	cfg.Version++
	cfg.UserIDs = []int64{9}
	m.Configure(cfg)
	if Active(BeginSocketTurn(socket, "gpt-6-astra")) {
		t.Fatal("socket turn was sampled after the user was excluded")
	}
	FinishSocketTurn(socket)
}

func TestCaptureUsesMostSpecificAllowlistEntry(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ModelAllowlist = []string{"common", "openai:common"}
	m.Configure(cfg)
	for _, tc := range []struct{ provider, model, want string }{
		{"openai", "common", "openai:common"},
		{"another", "common", "common"},
		{"openai", "unlisted", ""},
	} {
		ctx := m.Begin(t.Context(), 12, 9, "", "client-alias", "")
		attempt := Start(ctx, tc.provider, tc.model, "http", "upstream_http_entity")
		if tc.want == "" {
			if attempt != nil {
				t.Fatal("accepted unlisted model")
			}
		} else if attempt == nil || attempt.Model != tc.model || attempt.batchModel != tc.want {
			t.Errorf("unexpected partition for %s/%s: %+v", tc.provider, tc.model, attempt)
		}
		Finish(ctx)
	}
}
