// Opt-in public-gateway read acceptance. Credentials arrive on stdin and are
// never logged; the tool does not submit model work or mutate project facts.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	sdk "media_agent/packages/platform-go-sdk"
	"os"
	"time"
)

func run() error {
	var in struct{ BaseURL, Token, ProjectID, RunID, TaskID string }
	if e := json.NewDecoder(os.Stdin).Decode(&in); e != nil {
		return fmt.Errorf("invalid acceptance input")
	}
	client, e := sdk.NewTeamwork(sdk.TeamworkConfig{BaseURL: in.BaseURL, Token: func(context.Context) (string, error) { return in.Token, nil }})
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	project, e := client.GetProject(ctx, in.ProjectID)
	if e != nil {
		return e
	}
	runs, e := client.ListRuns(ctx, sdk.TeamworkPageInput{ProjectID: in.ProjectID, Limit: 100})
	if e != nil {
		return e
	}
	detail, e := client.GetRun(ctx, in.RunID)
	if e != nil {
		return e
	}
	timeline, e := client.GetRunTimeline(ctx, sdk.TeamworkTimelineInput{RunID: in.RunID, Limit: 100})
	if e != nil {
		return e
	}
	task, e := client.GetProjectTask(ctx, in.TaskID)
	if e != nil {
		return e
	}
	if detail.Run.ProjectID != project.ID || detail.Run.CoordinatorSessionID != task.SessionID {
		return fmt.Errorf("acceptance identities differ")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"project_id": project.ID, "run_id": detail.Run.ID, "runs": len(runs.Runs), "sessions": len(detail.Sessions), "calls": len(timeline.Calls), "task_status": task.Status, "public_protocol": true})
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "Teamwork SDK acceptance failed:", e)
		os.Exit(1)
	}
}
