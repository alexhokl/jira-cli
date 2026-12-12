package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// workflowReadResponse is a canned response for POST /rest/api/3/workflows
var workflowReadResponse = `{
	"statuses": [
		{"id":"10","statusReference":"ref-todo","name":"To Do","statusCategory":"TODO","description":"` +
	`A very long description that is definitely longer than fifty characters"},
		{"id":"20","statusReference":"ref-done","name":"done","statusCategory":"DONE"}
	],
	"workflows": [{
		"id":"wf-1",
		"name":"Flow",
		"description":"Main flow",
		"isEditable":true,
		"version":{"id":"v1","versionNumber":3},
		"statuses":[
			{"statusReference":"ref-todo","properties":{"jira.issue.editable":"false","b.key":"` + longPropertyValue + `"},"layout":{"x":1.5,"y":2.5}},
			{"statusReference":"ref-done"},
			{"statusReference":"ref-orphan","properties":{"k":"v"}}
		],
		"transitions":[
			{"id":"1","name":"Finish","description":"Close it","type":"DIRECTED","toStatusReference":"ref-done",
			 "links":[{"fromStatusReference":"ref-todo","fromPort":0,"toPort":1}],"properties":{"p":"q"}}
		]
	}]
}`

var longPropertyValue = strings.Repeat("v", 70)

func TestRunListWorkflowStatus(t *testing.T) {
	t.Run("table", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: workflowReadResponse}})
		listWorkflowStatusOpts = listWorkflowStatusOptions{name: "Flow"}
		defer func() { listWorkflowStatusOpts = listWorkflowStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runListWorkflowStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Index(out, "done") > strings.Index(out, "To Do") {
			t.Errorf("expected case-insensitive sort:\n%s", out)
		}
		for _, want := range []string{`Statuses in workflow "Flow":`, "ID  NAME", "...", "Found 2 statuses"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: workflowReadResponse}})
		listWorkflowStatusOpts = listWorkflowStatusOptions{name: "Flow", format: "json"}
		defer func() { listWorkflowStatusOpts = listWorkflowStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runListWorkflowStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []workflowStatusInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[0].ID != "20" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("no statuses, not found and error", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: `{"workflows":[{"name":"Flow"}],"statuses":[]}`}})
		listWorkflowStatusOpts = listWorkflowStatusOptions{name: "Flow"}
		defer func() { listWorkflowStatusOpts = listWorkflowStatusOptions{} }()
		out, err := captureStdout(t, func() error { return runListWorkflowStatus(nil, nil) })
		if err != nil || !strings.Contains(out, "No statuses found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: `{"workflows":[]}`}})
		if err := runListWorkflowStatus(nil, nil); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("expected not found, got %v", err)
		}

		useRecordingRouter(t, nil)
		if err := runListWorkflowStatus(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get workflow") {
			t.Errorf("expected error, got %v", err)
		}
	})
}

func TestRunListWorkflowStatusProperties(t *testing.T) {
	t.Run("table", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: workflowReadResponse}})
		listWorkflowStatusPropertiesOpts = listWorkflowStatusPropertiesOptions{name: "Flow"}
		defer func() { listWorkflowStatusPropertiesOpts = listWorkflowStatusPropertiesOptions{} }()

		out, err := captureStdout(t, func() error { return runListWorkflowStatusProperties(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{
			`Status properties in workflow "Flow":`,
			"ref-orphan",
			"jira.issue.editable",
			strings.Repeat("v", 57) + "...",
			"Found 3 properties",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		// sorted by status name, then key
		if strings.Index(out, "ref-orphan") > strings.Index(out, "To Do") {
			t.Errorf("expected status sort:\n%s", out)
		}
		if strings.Index(out, "b.key") > strings.Index(out, "jira.issue.editable") {
			t.Errorf("expected key sort:\n%s", out)
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: workflowReadResponse}})
		listWorkflowStatusPropertiesOpts = listWorkflowStatusPropertiesOptions{name: "Flow", format: "json"}
		defer func() { listWorkflowStatusPropertiesOpts = listWorkflowStatusPropertiesOptions{} }()

		out, err := captureStdout(t, func() error { return runListWorkflowStatusProperties(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []statusPropertyInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 3 {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("none, not found and error", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: `{"workflows":[{"name":"Flow","statuses":[{"statusReference":"a"}]}]}`}})
		listWorkflowStatusPropertiesOpts = listWorkflowStatusPropertiesOptions{name: "Flow"}
		defer func() { listWorkflowStatusPropertiesOpts = listWorkflowStatusPropertiesOptions{} }()
		out, err := captureStdout(t, func() error { return runListWorkflowStatusProperties(nil, nil) })
		if err != nil || !strings.Contains(out, `No status properties found in workflow "Flow"`) {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: `{"workflows":[]}`}})
		if err := runListWorkflowStatusProperties(nil, nil); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("expected not found, got %v", err)
		}

		useRecordingRouter(t, nil)
		if err := runListWorkflowStatusProperties(nil, nil); err == nil {
			t.Error("expected error")
		}
	})
}

func TestRunUpdateWorkflowStatusProperty(t *testing.T) {
	setOpts := func(status string) {
		updateWorkflowStatusPropertyOpts = updateWorkflowStatusPropertyOptions{
			workflowName: "Flow", statusName: status, property: "jira.issue.editable", value: "true",
		}
	}
	defer func() { updateWorkflowStatusPropertyOpts = updateWorkflowStatusPropertyOptions{} }()

	t.Run("success", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/workflows":        {body: workflowReadResponse},
			"POST /rest/api/3/workflows/update": {body: `{}`},
		})
		setOpts("DONE")

		out, err := captureStdout(t, func() error { return runUpdateWorkflowStatusProperty(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, `Updated property "jira.issue.editable" on status "DONE" in workflow "Flow"`) {
			t.Errorf("unexpected output %q", out)
		}
		req, ok := rr.find(http.MethodPost, "/rest/api/3/workflows/update")
		if !ok {
			t.Fatal("expected update request")
		}
		wf := req.jsonBody(t)["workflows"].([]any)[0].(map[string]any)
		if wf["id"] != "wf-1" || wf["description"] != "Main flow" {
			t.Errorf("unexpected workflow update %v", wf)
		}
		if version, _ := wf["version"].(map[string]any); version["versionNumber"] != float64(3) {
			t.Errorf("expected version to be carried over, got %v", wf["version"])
		}
		statuses := wf["statuses"].([]any)
		if len(statuses) != 3 {
			t.Fatalf("expected 3 status updates, got %d", len(statuses))
		}
		byRef := map[string]map[string]any{}
		for _, s := range statuses {
			m := s.(map[string]any)
			byRef[m["statusReference"].(string)] = m
		}
		if props := byRef["ref-done"]["properties"].(map[string]any); props["jira.issue.editable"] != "true" {
			t.Errorf("expected property set on done status, got %v", props)
		}
		if props := byRef["ref-todo"]["properties"].(map[string]any); props["jira.issue.editable"] != "false" {
			t.Errorf("expected other status untouched, got %v", props)
		}
		if layout, _ := byRef["ref-todo"]["layout"].(map[string]any); layout["x"] != 1.5 || layout["y"] != 2.5 {
			t.Errorf("expected layout to be preserved, got %v", byRef["ref-todo"]["layout"])
		}
		transitions := wf["transitions"].([]any)
		tr := transitions[0].(map[string]any)
		if tr["id"] != "1" || tr["name"] != "Finish" || tr["toStatusReference"] != "ref-done" || tr["type"] != "DIRECTED" || tr["description"] != "Close it" {
			t.Errorf("unexpected transition update %v", tr)
		}
		if links, _ := tr["links"].([]any); len(links) != 1 {
			t.Errorf("expected links to be preserved, got %v", tr["links"])
		}
	})

	errorCases := []struct {
		name     string
		response string
		status   string
		wantErr  string
	}{
		{"workflow not found", `{"workflows":[]}`, "DONE", "not found"},
		{"not editable", `{"workflows":[{"id":"x","isEditable":false}]}`, "DONE", "is not editable"},
		{"unknown status", workflowReadResponse, "Nope", `status "Nope" not found in workflow "Flow"`},
		{"status not in workflow", `{"statuses":[{"statusReference":"r","name":"Gone"}],"workflows":[{"id":"x","isEditable":true,"version":{}}]}`, "Gone", "not found in workflow statuses"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			rr := useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/workflows": {body: tt.response}})
			setOpts(tt.status)
			err := runUpdateWorkflowStatusProperty(nil, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %q, got %v", tt.wantErr, err)
			}
			if rr.count(http.MethodPost, "/rest/api/3/workflows/update") != 0 {
				t.Error("expected no update request")
			}
		})
	}

	t.Run("read error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		setOpts("DONE")
		if err := runUpdateWorkflowStatusProperty(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get workflow") {
			t.Errorf("expected error, got %v", err)
		}
	})

	t.Run("update error", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/workflows":        {body: workflowReadResponse},
			"POST /rest/api/3/workflows/update": {status: http.StatusBadRequest, body: `{"errorMessages":["conflict"]}`},
		})
		setOpts("To Do")
		if err := runUpdateWorkflowStatusProperty(nil, nil); err == nil || !strings.Contains(err.Error(), "conflict") {
			t.Errorf("expected error with body, got %v", err)
		}
	})
}

func TestRunListWorkflows(t *testing.T) {
	setFlag := func(t *testing.T, name, value string) {
		t.Helper()
		if err := listWorkflowsCmd.Flags().Set(name, value); err != nil {
			t.Fatalf("set flag %s: %v", name, err)
		}
		t.Cleanup(func() { _ = listWorkflowsCmd.Flags().Set(name, "false") })
	}
	workflow := func(name, desc string) map[string]any {
		return map[string]any{"id": map[string]any{"name": name, "entityId": "e-" + name}, "description": desc}
	}

	t.Run("paginates with filters", func(t *testing.T) {
		var queries []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			queries = append(queries, r.URL.RawQuery)
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(toJSON(t, map[string]any{"isLast": false, "values": []any{workflow("zeta", strings.Repeat("d", 70))}})))
				return
			}
			_, _ = w.Write([]byte(toJSON(t, map[string]any{"isLast": true, "values": []any{workflow("Alpha", "first")}})))
		})
		setFlag(t, "active", "true")
		listWorkflowsOpts = listWorkflowsOptions{query: "flow"}
		defer func() { listWorkflowsOpts = listWorkflowsOptions{} }()

		out, err := captureStdout(t, func() error { return runListWorkflows(listWorkflowsCmd, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Index(out, "Alpha") > strings.Index(out, "zeta") {
			t.Errorf("expected sorted output:\n%s", out)
		}
		if !strings.Contains(out, strings.Repeat("d", 57)+"...") || !strings.Contains(out, "Found 2 workflows") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if len(queries) != 2 || !strings.Contains(queries[0], "queryString=flow") || !strings.Contains(queries[0], "isActive=true") || !strings.Contains(queries[1], "startAt=1") {
			t.Errorf("unexpected queries %v", queries)
		}
	})

	t.Run("inactive max results json", func(t *testing.T) {
		var query string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			query = r.URL.RawQuery
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(toJSON(t, map[string]any{"isLast": false, "values": []any{workflow("A", ""), workflow("B", ""), workflow("C", "")}})))
		})
		setFlag(t, "inactive", "true")
		listWorkflowsOpts = listWorkflowsOptions{maxResults: 2, format: "json"}
		defer func() { listWorkflowsOpts = listWorkflowsOptions{} }()

		out, err := captureStdout(t, func() error { return runListWorkflows(listWorkflowsCmd, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []workflowInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
		if !strings.Contains(query, "isActive=false") {
			t.Errorf("expected isActive=false in %q", query)
		}
	})

	t.Run("empty and error", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, `{"isLast":true,"values":[]}`))
		listWorkflowsOpts = listWorkflowsOptions{}
		out, err := captureStdout(t, func() error { return runListWorkflows(listWorkflowsCmd, nil) })
		if err != nil || !strings.Contains(out, "No workflows found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useMockServer(t, mockJSONHandler(http.StatusBadRequest, buildErrorResponse("bad", 400)))
		err = runListWorkflows(listWorkflowsCmd, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to get workflows") {
			t.Errorf("expected error, got %v", err)
		}
	})
}
