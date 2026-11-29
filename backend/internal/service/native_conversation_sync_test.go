package service

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func validNativeConversationFixture() NativeConversationSnapshot {
	now := time.Now().UTC()
	return NativeConversationSnapshot{
		Version: 1,
		Title:   "跨设备历史",
		Messages: []NativeConversationMessage{{
			ID: "run:0", TurnID: "run:0", Role: "user", Text: "你好", CreatedAt: now,
		}},
		Files: []NativeConversationFile{{
			VersionID: uuid.NewString(), State: "local_unavailable", Name: "报告.xlsx", MIME: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		}},
	}
}

func TestNativeConversationSnapshotValidation(t *testing.T) {
	tests := []struct {
		name   string
		valid  bool
		mutate func(*NativeConversationSnapshot)
	}{
		{name: "basic valid snapshot", valid: true},
		{name: "does not expose an unsynced cloud identifier", mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Files[0].ResourceID = uuid.NewString()
		}},
		{name: "accepts explicitly synced file metadata", valid: true, mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Files[0] = NativeConversationFile{VersionID: uuid.NewString(), State: "synced", Name: "a.txt", MIME: "text/plain",
				ResourceID: uuid.NewString(), CloudVersionID: uuid.NewString(), SHA256: strings.Repeat("a", 64), Bytes: 3}
		}},
		{name: "forbids untrusted HTML in location metadata by bounding it", mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Citations = []NativeConversationCitation{{Title: strings.Repeat("x", 501)}}
		}},
		{name: "forbids script URLs in citation metadata", mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Citations = []NativeConversationCitation{{Title: "safe label", URL: "javascript:alert(1)"}}
		}},
		{name: "caps messages", mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Messages = make([]NativeConversationMessage, 20_001)
		}},
		{name: "requires user text roles", mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Messages[0].Role = "system"
		}},
		{name: "caps snapshot bytes", mutate: func(snapshot *NativeConversationSnapshot) {
			snapshot.Messages[0].Text = strings.Repeat("x", NativeConversationSnapshotMaxBytes)
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := validNativeConversationFixture()
			if test.mutate != nil {
				test.mutate(&snapshot)
			}
			valid := validNativeConversationSnapshot(snapshot)
			if valid != test.valid {
				t.Fatalf("validNativeConversationSnapshot() = %v, want %v", valid, test.valid)
			}
		})
	}
}
