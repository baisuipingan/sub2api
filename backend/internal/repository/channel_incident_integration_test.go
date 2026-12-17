//go:build integration

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// A recompute replaces global time slices. Run it in a dedicated database
// inside the test container so no fixture affects other suites or vice versa.
func monitorTestDatabase(t *testing.T) (*sql.DB, *dbent.Client) {
	t.Helper()
	ctx := context.Background()
	dsn, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	name := fmt.Sprintf("monitor_test_%d", time.Now().UnixNano())
	_, err = integrationDB.ExecContext(ctx, "CREATE DATABASE "+pq.QuoteIdentifier(name))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DROP DATABASE "+pq.QuoteIdentifier(name))
		require.NoError(t, err)
	})
	dsn.Path = "/" + name
	db, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	require.NoError(t, ApplyMigrations(ctx, db))
	return db, client
}

// Real PostgreSQL migration, source tables, classifiers, rollups and action
// ledger. The harness creates disposable database/redis containers.
func TestChannelIncidentProjection(t *testing.T) {
	ctx := context.Background()
	monitorDB, monitorClient := monitorTestDatabase(t)
	r := &channelMonitorV2Repository{db: monitorDB}
	user := mustCreateUser(t, monitorClient, &service.User{})
	group := mustCreateGroup(t, monitorClient, &service.Group{Name: "Incident replay"})
	key := mustCreateApiKey(t, monitorClient, &service.APIKey{UserID: user.ID, GroupID: &group.ID})
	a := mustCreateAccount(t, monitorClient, &service.Account{Name: "incident-one"})
	b := mustCreateAccount(t, monitorClient, &service.Account{Name: "incident-two"})
	now := time.Now().UTC().Truncate(time.Minute)
	start := now.Add(-10 * time.Minute)
	cfg, err := r.GetConfig(ctx)
	require.NoError(t, err)
	require.NotNil(t, cfg.Incidents)
	require.False(t, cfg.Incidents.AutoProbe)
	require.Equal(t, 12, cfg.Incidents.DailyLimit)
	cfg.GroupIDs = []int64{group.ID}
	cfg.Platforms = []service.ChannelMonitorV2PlatformConfig{{Platform: "anthropic", Enabled: true, Models: []string{"visible", "quiet"}}}
	cfg.IgnoredErrorCategories = []string{"upstream_balance", "quota_or_balance", "upstream_forbidden"}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := monitorDB.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO account_groups(account_id,group_id) VALUES ($1,$3),($2,$3)`, a.ID, b.ID, group.ID)
	failure := func(id, model string, acct int64, at time.Time, owner string, code int, msg string) {
		t.Helper()
		up := 0
		if owner == "provider" {
			up = 403
		}
		exec(`INSERT INTO ops_error_logs (group_id,api_key_id,account_id,user_id,client_request_id,request_id,model,created_at,error_owner,status_code,upstream_status_code,error_message,error_phase,error_type,inbound_endpoint,stream)
    VALUES ($1,$2,$3,$4,$5,$5,$6,$7,$8,$9,$10,$11,'upstream','api_error','/v1/messages',true)`, group.ID, key.ID, acct, user.ID, id, model, at, owner, code, up, msg)
	}
	success := func(id, model string, at time.Time) {
		t.Helper()
		exec(`INSERT INTO usage_logs(group_id,user_id,api_key_id,account_id,request_id,model,created_at,output_tokens,stream)
     VALUES ($1,$2,$3,$4,$5,$6,$7,8,true)`, group.ID, user.ID, key.ID, a.ID, "client:"+id, model, at)
	}
	first := start.Add(-2 * time.Minute)
	failure("user-quota", "visible", a.ID, first, "client", 403, "Insufficient balance")
	failure("user-cancel", "visible", a.ID, first, "provider", 499, "Insufficient account balance")
	failure("unclassified", "visible", a.ID, first, "provider", 403, "access refused")
	failure("routed", "visible", a.ID, first, "provider", 403, "Insufficient account balance")
	success("routed", "visible", first.Add(5*time.Second))
	for i := 0; i < 37; i++ {
		id := fmt.Sprintf("service-%02d", i)
		when := first.Add(time.Duration(20+i*2) * time.Second)
		model, acct := "visible", a.ID
		if i%2 == 1 {
			model, acct = "not-displayed", b.ID
		}
		failure(id, model, acct, when, "provider", 403, "Insufficient account balance")
		if i == 0 {
			failure(id, model, acct, when, "provider", 403, "Insufficient account balance")
		}
	}
	require.NoError(t, r.RecomputeRange(ctx, start.Add(-40*time.Minute), start))
	items, err := r.RefreshIncidents(ctx, start, *cfg)
	require.NoError(t, err)
	require.Len(t, items, 3)
	var episode service.ChannelIncident
	for _, x := range items {
		require.Equal(t, "upstream_balance", x.Current.Cause)
		require.Equal(t, "messages", x.Current.Protocol)
		if x.Model == "" {
			require.True(t, x.Current.Wide)
		}
		if x.Model == "visible" {
			episode = *x.Current
		}
	}
	require.Positive(t, episode.ID)
	var aggregated int
	err = monitorDB.QueryRowContext(ctx, `SELECT coalesce(sum(error_requests),0) FROM channel_monitor_v2_error_metrics_1m WHERE group_id=$1 AND error_category='upstream_balance' AND taxonomy_version=2`, group.ID).Scan(&aggregated)
	require.NoError(t, err)
	require.Equal(t, 38, aggregated)
	svc := service.NewChannelMonitorV2Service(r)
	f, err := svc.ParseFilter("1d", nil, nil, nil)
	require.NoError(t, err)
	f.RestrictGroups = true
	report, err := r.IncidentStatus(ctx, f, *cfg, false)
	require.NoError(t, err)
	require.Empty(t, report.Rows)
	f.AllowedGroupIDs = []int64{group.ID}
	require.NoError(t, r.RecomputeRange(ctx, start.Add(-time.Minute), now))
	_, err = r.RefreshIncidents(ctx, now, *cfg)
	require.NoError(t, err)
	report, err = r.IncidentStatus(ctx, f, *cfg, false)
	require.NoError(t, err)
	require.Len(t, report.Rows, 3)
	require.False(t, report.Delayed)
	require.Equal(t, service.IncidentDown, report.Rows[0].Status)
	require.True(t, report.Rows[2].Inherited)
	require.Len(t, report.Rows[0].Slots, 48)
	require.Contains(t, report.Rows[0].Slots, service.IncidentStale)
	public, err := json.Marshal(report)
	require.NoError(t, err)
	for _, s := range []string{"not-displayed", "diagnostics", "upstream_balance", "last_success", "recipient", "request_count"} {
		require.NotContains(t, string(public), s)
	}
	report, err = r.IncidentStatus(ctx, f, *cfg, true)
	require.NoError(t, err)
	require.Len(t, report.Rows, 4)
	require.Equal(t, service.IncidentCounts{OK: 1, Failed: 37, Excluded: 2, Uncertain: 1}, report.Rows[0].Diagnostics.IncidentCounts)
	// Overlapping workers must reserve the same paid check exactly once.
	type reservation struct {
		id  int64
		rid string
		err error
	}
	claims := make(chan reservation, 2)
	for i := 0; i < 2; i++ {
		go func() {
			id, rid, claimErr := r.ClaimAction(ctx, episode, "probe", 1, key.ID, 1)
			claims <- reservation{id, rid, claimErr}
		}()
	}
	one, two := <-claims, <-claims
	require.NoError(t, one.err)
	require.NoError(t, two.err)
	if one.id == 0 {
		one, two = two, one
	}
	require.Positive(t, one.id)
	require.NotEmpty(t, one.rid)
	require.Zero(t, two.id)
	id, rid := one.id, one.rid
	open, err := r.OpenIncident(ctx, episode.ID)
	require.NoError(t, err)
	require.Equal(t, "visible", open.Model)
	narrowed := f
	narrowed.Models = []string{"quiet"}
	limitedReport, err := r.IncidentStatus(ctx, narrowed, *cfg, false)
	require.NoError(t, err)
	require.Len(t, limitedReport.Rows, 2)
	require.Equal(t, service.IncidentDown, limitedReport.Rows[0].Status)
	require.True(t, limitedReport.Rows[1].Inherited)
	require.NoError(t, r.FinishAction(ctx, id, "pass"))
	duplicate, _, err := r.ClaimAction(ctx, episode, "probe", 2, key.ID, 1)
	require.NoError(t, err)
	require.Zero(t, duplicate)
	// Move only the reservation into the same historical minute as the mock
	// verification. Its usage and error must be excluded from both rollups.
	exec(`UPDATE channel_monitor_v2_actions SET started_at=$2 WHERE id=$1`, id, now.Add(-3*time.Minute))
	success(rid, "visible", now.Add(-2*time.Minute))
	failure(rid, "visible", a.ID, now.Add(-time.Minute), "provider", 403, "Insufficient balance")
	require.NoError(t, r.RecomputeRange(ctx, start, now))
	report, err = r.IncidentStatus(ctx, f, *cfg, true)
	require.NoError(t, err)
	require.Equal(t, service.IncidentCounts{OK: 1, Failed: 37, Excluded: 2, Uncertain: 1}, report.Rows[0].Diagnostics.IncidentCounts)
	require.Equal(t, "pass", report.Rows[1].Diagnostics.ProbeResult)
	duplicate, _, err = r.ClaimAction(ctx, episode, "probe", 3, key.ID, 1)
	require.NoError(t, err)
	require.Zero(t, duplicate)
	for i := 0; i < 3; i++ {
		success(fmt.Sprintf("confirmed-%d", i), "visible", now.Add(-time.Duration(i+1)*time.Minute))
	}
	require.NoError(t, r.RecomputeRange(ctx, start, now))
	_, err = r.RefreshIncidents(ctx, now, *cfg)
	require.NoError(t, err)
	report, err = r.IncidentStatus(ctx, f, *cfg, false)
	require.NoError(t, err)
	require.Equal(t, service.IncidentRecovered, report.Rows[1].Status)
	require.NotEqual(t, service.IncidentRecovered, report.Rows[0].Status)
	for i := 0; i < 3; i++ {
		success(fmt.Sprintf("other-%d", i), "not-displayed", now.Add(-time.Duration(i+1)*time.Minute))
	}
	require.NoError(t, r.RecomputeRange(ctx, start, now))
	_, err = r.RefreshIncidents(ctx, now, *cfg)
	require.NoError(t, err)
	report, err = r.IncidentStatus(ctx, f, *cfg, false)
	require.NoError(t, err)
	require.Equal(t, service.IncidentRecovered, report.Rows[0].Status)
	open, err = r.OpenIncident(ctx, episode.ID)
	require.NoError(t, err)
	require.Nil(t, open)
	expired, _, err := r.ClaimAction(ctx, episode, "probe", 4, key.ID, 48)
	require.NoError(t, err)
	require.Zero(t, expired)
	// Replaying the aggregate must not reopen a resolved event.
	_, err = r.RefreshIncidents(ctx, now, *cfg)
	require.NoError(t, err)
	var opened int64
	require.NoError(t, monitorDB.QueryRowContext(ctx, `SELECT count(*) FROM channel_monitor_v2_incidents WHERE group_id=$1 AND resolved_at IS NULL`, group.ID).Scan(&opened))
	require.Zero(t, opened)
	exec(`DELETE FROM channel_monitor_v2_service_coverage WHERE bucket_start=$1`, now.Add(-12*time.Minute))
	lo, hi, err := r.IncidentGap(ctx, now)
	require.NoError(t, err)
	require.Equal(t, time.Hour, hi.Sub(lo))
	require.True(t, hi.Equal(now.Add(-11*time.Minute)))
}

func TestChannelIncidentPolicyRoundTrip(t *testing.T) {
	ctx := context.Background()
	monitorDB, _ := monitorTestDatabase(t)
	repo := &channelMonitorV2Repository{db: monitorDB}
	original, err := repo.GetConfig(ctx)
	require.NoError(t, err)
	cfg := *original
	cfg.Incidents = &service.IncidentPolicy{DailyLimit: 7, ReminderMinutes: 90, Bindings: []service.ProbeBinding{{GroupID: 2, KeyID: 7, OwnerID: 11, Models: []string{"opus"}}}}
	updated, err := repo.UpdateConfig(ctx, cfg, original.Version)
	require.NoError(t, err)
	require.Equal(t, cfg.Incidents, updated.Incidents)
	_, err = repo.UpdateConfig(ctx, cfg, original.Version)
	require.ErrorIs(t, err, service.ErrChannelMonitorV2ConfigConflict)
	// A pre-upgrade settings form omits the policy entirely.
	legacy := *updated
	legacy.Incidents = nil
	saved, err := repo.UpdateConfig(ctx, legacy, updated.Version)
	require.NoError(t, err)
	require.Equal(t, cfg.Incidents, saved.Incidents)
	loaded, err := repo.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, cfg.Incidents, loaded.Incidents)
}
