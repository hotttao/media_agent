package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	sdk "media_agent/packages/platform-go-sdk"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestTeamworkUsesGeneratedPublicProtocolAndRotatablePersonalCredential(t *testing.T) {
	var mu sync.Mutex
	tokens := []string{}
	consent := ""
	internal := false
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		tokens = append(tokens, r.Header.Get("Authorization"))
		internal = internal || r.Header.Get("X-Control-Service-Token") != ""
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/teamwork-projects":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["request_key"] != "stable" || in["shared_directory"] != true {
				t.Error("creation protocol mismatch", in)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":"project","version":3,"shared_enabled":true,"members":[],"resource_state":"pending"}`))
		case "/api/v1/teamwork-projects/project/members":
			var in struct {
				Consent string `json:"mount_consent"`
				Confirm bool   `json:"confirm"`
				Version int64  `json:"expected_version"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			consent = in.Consent
			if in.Confirm || in.Version != 3 {
				t.Error("mount consent conflated with membership or CAS", in)
			}
			_, _ = w.Write([]byte(`{"id":"project","version":4,"members":[{"workspace_id":"member","mount_consent":true}]}`))
		case "/api/v1/teamwork-projects/project/runs":
			_, _ = w.Write([]byte(`{"runs":[{"id":"run","coordinator_session_id":"coordinator","roster_version":4}],"next_cursor":"run"}`))
		case "/api/v1/teamwork-runs/run/timeline":
			if r.URL.Query().Get("after") != "previous" || r.URL.Query().Get("limit") != "10" {
				t.Error("paging query lost", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"calls":[{"call_id":"call","result_json":"{\"text\":\"done\"}","result_revision":2}],"next_cursor":"call"}`))
		case "/api/v1/teamwork-runs/run/chat":
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"task_id":"task","session_id":"coordinator","status":"queued"}`))
		case "/api/v1/teamwork-runs/forbidden":
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"error":"secret must not appear in SDK error"}`))
		default:
			t.Error("unexpected route", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer remote.Close()
	token := "first"
	client, e := sdk.NewTeamwork(sdk.TeamworkConfig{BaseURL: remote.URL, Token: func(context.Context) (string, error) { return token, nil }})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	p, e := client.CreateProject(ctx, sdk.TeamworkCreateInput{CoordinatorWorkspaceID: "coordinator", RequestKey: "stable", SharedDirectory: true})
	if e != nil || p.ID != "project" || p.Version != 3 || !p.SharedEnabled {
		t.Fatal(p, e)
	}
	token = "second"
	p, e = client.PutProjectMember(ctx, sdk.TeamworkMemberInput{ProjectID: p.ID, WorkspaceID: "member", ExpectedVersion: 3, MountConsent: "allow"})
	if e != nil || p.Version != 4 || len(p.Members) != 1 || !p.Members[0].MountConsent {
		t.Fatal(p, e)
	}
	runs, e := client.ListRuns(ctx, sdk.TeamworkPageInput{ProjectID: p.ID})
	if e != nil || len(runs.Runs) != 1 || runs.Runs[0].RosterVersion != 4 || runs.NextCursor != "run" {
		t.Fatal(runs, e)
	}
	timeline, e := client.GetRunTimeline(ctx, sdk.TeamworkTimelineInput{RunID: "run", After: "previous", Limit: 10})
	if e != nil || len(timeline.Calls) != 1 || timeline.Calls[0].ResultRevision != 2 || timeline.NextCursor != "call" {
		t.Fatal(timeline, e)
	}
	task, e := client.SendProjectChat(ctx, sdk.TeamworkChatInput{RunID: "run", RequestKey: "message", Message: "coordinate"})
	if e != nil || task.TaskID != "task" || task.Status != "queued" {
		t.Fatal(task, e)
	}
	_, e = client.GetRun(ctx, "forbidden")
	var failure *sdk.Error
	if !errors.As(e, &failure) || failure.StatusCode != 403 {
		t.Fatal("typed permission error lost", e)
	}
	mu.Lock()
	defer mu.Unlock()
	if internal || consent != "allow" || len(tokens) != 6 || tokens[0] != "Bearer first" || tokens[1] != "Bearer second" {
		t.Fatal(tokens, internal, consent)
	}
}
