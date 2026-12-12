package cmd

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// customFieldsJSON is a GET /rest/api/3/field response with typed custom fields
func customFieldsJSON(t *testing.T) string {
	return toJSON(t, []map[string]any{
		{"id": "summary", "name": "Summary", "custom": false},
		{"id": "customfield_10001", "name": "Team", "custom": true,
			"schema": map[string]any{"type": "option", "custom": "com.atlassian.jira.plugin.system.customfieldtypes:select"}},
		{"id": "customfield_10002", "name": "Story Points", "custom": true,
			"schema": map[string]any{"type": "number", "custom": "com.atlassian.jira.plugin.system.customfieldtypes:float"}},
		{"id": "customfield_10003", "name": "Notes", "custom": true,
			"schema": map[string]any{"type": "string", "custom": "com.atlassian.jira.plugin.system.customfieldtypes:textfield"}},
	})
}

// createMetaJSON is a create metadata response listing allowed values for Team
func createMetaJSON(t *testing.T) string {
	return toJSON(t, map[string]any{
		"total": 1,
		"fields": []map[string]any{{
			"fieldId": "customfield_10001", "key": "customfield_10001", "name": "Team",
			"operations": []string{"set"}, "required": false,
			"schema":        map[string]any{"type": "option"},
			"allowedValues": []any{map[string]any{"id": "500", "value": "Alpha"}, map[string]any{"id": "501", "value": "Beta"}},
		}},
	})
}

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestRunCreateIssue(t *testing.T) {
	baseRoutes := func(t *testing.T) map[string]mockRoute {
		return map[string]mockRoute{
			"POST /rest/api/3/issue":                              {status: http.StatusCreated, body: `{"id":"10050","key":"PROJ-50"}`},
			"GET /rest/api/3/myself":                              {body: `{"accountId":"me-123"}`},
			"GET /rest/api/3/field":                               {body: customFieldsJSON(t)},
			"GET /rest/api/3/issuetype":                           {body: `[{"id":"10","name":"Task"}]`},
			"GET /rest/api/3/issue/createmeta/PROJ/issuetypes/10": {body: createMetaJSON(t)},
			"POST /rest/agile/1.0/sprint/77/issue":                {status: http.StatusNoContent},
		}
	}

	t.Run("all fields", func(t *testing.T) {
		rr := useRecordingRouter(t, baseRoutes(t))
		createIssueOpts = createIssueOptions{
			project:         "PROJ",
			issueType:       "Task",
			summary:         "New thing",
			descriptionFile: writeTempFile(t, "desc.md", "\n# Heading\n\nSome *text*\n"),
			priority:        "High",
			assignee:        "me",
			labels:          "a, b",
			components:      "API, Web",
			parent:          "PROJ-1",
			dueDate:         "2024-03-01",
			sprint:          "77",
			customFields:    []string{"team=beta", "Story Points=3", "Notes=hello"},
		}
		defer func() { createIssueOpts = createIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Issue created: PROJ-50") || !strings.Contains(out, "Issue PROJ-50 moved to sprint 77") {
			t.Errorf("unexpected output %q", out)
		}

		req, _ := rr.find(http.MethodPost, "/rest/api/3/issue")
		fields := req.jsonBody(t)["fields"].(map[string]any)
		checks := map[string]string{
			"project":           `map[key:PROJ]`,
			"issuetype":         `map[name:Task]`,
			"summary":           `New thing`,
			"priority":          `map[name:High]`,
			"assignee":          `map[id:me-123]`,
			"labels":            `[a b]`,
			"components":        `[map[name:API] map[name:Web]]`,
			"parent":            `map[key:PROJ-1]`,
			"duedate":           `2024-03-01`,
			"customfield_10001": `map[id:501]`,
			"customfield_10002": `3`,
			"customfield_10003": `hello`,
		}
		for key, want := range checks {
			if got := formatAny(fields[key]); got != want {
				t.Errorf("field %s = %s, want %s", key, got, want)
			}
		}
		if desc, _ := fields["description"].(map[string]any); desc["type"] != "doc" {
			t.Errorf("expected ADF description, got %v", fields["description"])
		}
		sprintReq, ok := rr.find(http.MethodPost, "/rest/agile/1.0/sprint/77/issue")
		if !ok || !strings.Contains(string(sprintReq.Body), "PROJ-50") {
			t.Errorf("expected sprint move request, got %+v", sprintReq)
		}
	})

	t.Run("minimal with empty description", func(t *testing.T) {
		rr := useRecordingRouter(t, baseRoutes(t))
		createIssueOpts = createIssueOptions{project: "PROJ", issueType: "Bug", summary: "S", descriptionFile: writeTempFile(t, "d.md", "   ")}
		defer func() { createIssueOpts = createIssueOptions{} }()

		if _, err := captureStdout(t, func() error { return runCreateIssue(nil, nil) }); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/issue")
		fields := req.jsonBody(t)["fields"].(map[string]any)
		if len(fields) != 3 {
			t.Errorf("expected only project, issuetype and summary, got %v", fields)
		}
	})

	errorCases := []struct {
		name    string
		opts    createIssueOptions
		routes  func(map[string]mockRoute)
		wantErr string
	}{
		{"missing description file", createIssueOptions{descriptionFile: "/nonexistent/desc.md"}, nil, "failed to read description file"},
		{"assignee lookup fails", createIssueOptions{assignee: "me"}, func(r map[string]mockRoute) { delete(r, "GET /rest/api/3/myself") }, "failed to resolve assignee"},
		{"custom field metadata fails", createIssueOptions{customFields: []string{"Team=a"}}, func(r map[string]mockRoute) { delete(r, "GET /rest/api/3/field") }, "failed to get custom field information"},
		{"bad custom field format", createIssueOptions{customFields: []string{"Team"}}, nil, "expected 'name=value'"},
		{"unknown custom field", createIssueOptions{customFields: []string{"Nope=1"}}, nil, `custom field "Nope" not found`},
		{"bad custom field value", createIssueOptions{customFields: []string{"Story Points=abc"}}, nil, "failed to convert value"},
		{"create fails", createIssueOptions{}, func(r map[string]mockRoute) {
			r["POST /rest/api/3/issue"] = mockRoute{status: http.StatusBadRequest, body: `{"errors":{"summary":"required"}}`}
		}, "required"},
		{"sprint fails", createIssueOptions{sprint: "88"}, nil, "issue created but failed to add to sprint"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			routes := baseRoutes(t)
			if tt.routes != nil {
				tt.routes(routes)
			}
			useRecordingRouter(t, routes)
			createIssueOpts = tt.opts
			createIssueOpts.project, createIssueOpts.issueType, createIssueOpts.summary = "PROJ", "Task", "S"
			defer func() { createIssueOpts = createIssueOptions{} }()

			_, err := captureStdout(t, func() error { return runCreateIssue(nil, nil) })
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

// formatAny renders decoded JSON values compactly for comparisons.
func formatAny(v any) string {
	return fmt.Sprint(v)
}

func TestRunUpdateIssue_Validation(t *testing.T) {
	tests := []struct {
		name    string
		opts    updateIssueOptions
		wantErr string
	}{
		{"nothing to update", updateIssueOptions{issueKey: "PROJ-1"}, "at least one field"},
		{"labels with add-label", updateIssueOptions{issueKey: "PROJ-1", labels: "a", addLabels: []string{"b"}}, "--labels cannot be used"},
		{"labels with delete-label", updateIssueOptions{issueKey: "PROJ-1", labels: "a", deleteLabels: []string{"b"}}, "--labels cannot be used"},
		{"link without type", updateIssueOptions{issueKey: "PROJ-1", linkIssue: "PROJ-2"}, "--link-type is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			updateIssueOpts = tt.opts
			defer resetUpdateIssueOpts()
			if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestRunUpdateIssue_Fields(t *testing.T) {
	rr := useRecordingRouter(t, map[string]mockRoute{
		"PUT /rest/api/3/issue/PROJ-1": {status: http.StatusNoContent},
		"GET /rest/api/3/myself":       {body: `{"accountId":"me-123"}`},
	})
	updateIssueOpts = updateIssueOptions{
		issueKey:        "PROJ-1",
		summary:         "Renamed",
		descriptionFile: writeTempFile(t, "d.md", "Updated **desc**"),
		priority:        "Low",
		assignee:        "me",
		addLabels:       []string{" new "},
		deleteLabels:    []string{"old"},
		components:      "Core",
		dueDate:         "none",
		parent:          "PROJ-0",
		noNotify:        true,
	}
	defer resetUpdateIssueOpts()

	out, err := captureStdout(t, func() error { return runUpdateIssue(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Issue PROJ-1 updated") {
		t.Errorf("unexpected output %q", out)
	}
	req, _ := rr.find(http.MethodPut, "/rest/api/3/issue/PROJ-1")
	if !strings.Contains(req.Query, "notifyUsers=false") {
		t.Errorf("expected notifyUsers=false, got %q", req.Query)
	}
	body := req.jsonBody(t)
	fields := body["fields"].(map[string]any)
	if fields["summary"] != "Renamed" || formatAny(fields["assignee"]) != "map[id:me-123]" || formatAny(fields["priority"]) != "map[name:Low]" {
		t.Errorf("unexpected fields %v", fields)
	}
	if v, ok := fields["duedate"]; !ok || v != nil {
		t.Errorf("expected duedate cleared, got %v", fields["duedate"])
	}
	if formatAny(fields["parent"]) != "map[key:PROJ-0]" || formatAny(fields["components"]) != "[map[name:Core]]" {
		t.Errorf("unexpected parent/components %v", fields)
	}
	labelOps := body["update"].(map[string]any)["labels"].([]any)
	if formatAny(labelOps) != "[map[add:new] map[remove:old]]" {
		t.Errorf("unexpected label ops %v", formatAny(labelOps))
	}
}

func TestRunUpdateIssue_UnassignAndReplaceLabels(t *testing.T) {
	rr := useRecordingRouter(t, map[string]mockRoute{
		"PUT /rest/api/3/issue/PROJ-1": {status: http.StatusNoContent},
	})
	updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", assignee: "none", labels: "x, y", dueDate: "2024-05-05", descriptionFile: writeTempFile(t, "d.md", "  ")}
	defer resetUpdateIssueOpts()

	if _, err := captureStdout(t, func() error { return runUpdateIssue(nil, nil) }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	req, _ := rr.find(http.MethodPut, "/rest/api/3/issue/PROJ-1")
	fields := req.jsonBody(t)["fields"].(map[string]any)
	if v, ok := fields["assignee"]; !ok || v != nil {
		t.Errorf("expected assignee cleared, got %v", fields["assignee"])
	}
	if formatAny(fields["labels"]) != "[x y]" || fields["duedate"] != "2024-05-05" {
		t.Errorf("unexpected fields %v", fields)
	}
	if _, ok := fields["description"]; ok {
		t.Error("expected blank description to be skipped")
	}
}

func TestRunUpdateIssue_CustomFields(t *testing.T) {
	rr := useRecordingRouter(t, map[string]mockRoute{
		"GET /rest/api/3/field":                               {body: customFieldsJSON(t)},
		"GET /rest/api/3/issue/PROJ-1":                        {body: `{"key":"PROJ-1","fields":{"issuetype":{"name":"Task"}}}`},
		"GET /rest/api/3/issuetype":                           {body: `[{"id":"10","name":"Task"}]`},
		"GET /rest/api/3/issue/createmeta/PROJ/issuetypes/10": {body: createMetaJSON(t)},
		"PUT /rest/api/3/issue/PROJ-1":                        {status: http.StatusNoContent},
	})
	updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", customFields: []string{"Team=Alpha", "Story Points=2.5"}}
	defer resetUpdateIssueOpts()

	if _, err := captureStdout(t, func() error { return runUpdateIssue(nil, nil) }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	req, _ := rr.find(http.MethodPut, "/rest/api/3/issue/PROJ-1")
	fields := req.jsonBody(t)["fields"].(map[string]any)
	if formatAny(fields["customfield_10001"]) != "map[id:500]" || fields["customfield_10002"] != 2.5 {
		t.Errorf("unexpected custom fields %v", fields)
	}

	errorCases := []struct {
		name    string
		fields  []string
		wantErr string
	}{
		{"bad format", []string{"Team"}, "expected 'name=value'"},
		{"unknown", []string{"Nope=1"}, "not found"},
		{"bad value", []string{"Story Points=x"}, "failed to convert value"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", customFields: tt.fields}
			if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}

	t.Run("metadata error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", customFields: []string{"Team=a"}}
		if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get custom field information") {
			t.Errorf("expected metadata error, got %v", err)
		}
	})
}

func TestRunUpdateIssue_Errors(t *testing.T) {
	t.Run("current user fails", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", assignee: "me"}
		defer resetUpdateIssueOpts()
		if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get current user") {
			t.Errorf("expected current user error, got %v", err)
		}
	})

	t.Run("missing description file", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", descriptionFile: filepath.Join(t.TempDir(), "missing.md")}
		defer resetUpdateIssueOpts()
		if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to read description file") {
			t.Errorf("expected file error, got %v", err)
		}
	})

	t.Run("edit fails with body", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"PUT /rest/api/3/issue/PROJ-1": {status: http.StatusBadRequest, body: `{"errors":{"priority":"invalid"}}`},
		})
		updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", priority: "Bogus"}
		defer resetUpdateIssueOpts()
		if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Errorf("expected edit error, got %v", err)
		}
	})
}

func TestRunUpdateIssue_Link(t *testing.T) {
	rr := useRecordingRouter(t, map[string]mockRoute{
		"POST /rest/api/3/issueLink": {status: http.StatusCreated},
	})
	updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", linkIssue: "PROJ-2", linkType: "Blocks"}
	defer resetUpdateIssueOpts()

	out, err := captureStdout(t, func() error { return runUpdateIssue(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Issue PROJ-1 linked to PROJ-2 with type 'Blocks'") || strings.Contains(out, "updated") {
		t.Errorf("unexpected output %q", out)
	}
	req, _ := rr.find(http.MethodPost, "/rest/api/3/issueLink")
	body := req.jsonBody(t)
	if formatAny(body["inwardIssue"]) != "map[key:PROJ-1]" || formatAny(body["outwardIssue"]) != "map[key:PROJ-2]" || formatAny(body["type"]) != "map[name:Blocks]" {
		t.Errorf("unexpected link body %v", body)
	}

	rr.routes["POST /rest/api/3/issueLink"] = mockRoute{status: http.StatusNotFound, body: `{"errorMessages":["No link type"]}`}
	if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), "No link type") {
		t.Errorf("expected link error, got %v", err)
	}
}

func TestRunUpdateIssue_Transition(t *testing.T) {
	transitions := `{"transitions":[{"id":"11","name":"Start","to":{"name":"In Progress"}},{"id":"31","name":"Done","to":{"name":"Done"}}]}`

	tests := []struct {
		name       string
		transition string
	}{
		{"by name", "start"},
		{"by id", "11"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := useRecordingRouter(t, map[string]mockRoute{
				"GET /rest/api/3/issue/PROJ-1/transitions":  {body: transitions},
				"POST /rest/api/3/issue/PROJ-1/transitions": {status: http.StatusNoContent},
			})
			updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", transition: tt.transition}
			defer resetUpdateIssueOpts()

			out, err := captureStdout(t, func() error { return runUpdateIssue(nil, nil) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(out, "Issue PROJ-1 transitioned to 'In Progress'") {
				t.Errorf("unexpected output %q", out)
			}
			req, _ := rr.find(http.MethodPost, "/rest/api/3/issue/PROJ-1/transitions")
			if formatAny(req.jsonBody(t)["transition"]) != "map[id:11]" {
				t.Errorf("unexpected transition body %s", req.Body)
			}
		})
	}

	errorCases := []struct {
		name    string
		routes  map[string]mockRoute
		wantErr string
	}{
		{"get fails", nil, "failed to get available transitions"},
		{"none available", map[string]mockRoute{"GET /rest/api/3/issue/PROJ-1/transitions": {body: `{"transitions":[]}`}}, "no transitions available"},
		{"unknown transition", map[string]mockRoute{"GET /rest/api/3/issue/PROJ-1/transitions": {body: transitions}}, "available transitions: Start (ID: 11), Done (ID: 31)"},
		{"post fails", map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/transitions":  {body: transitions},
			"POST /rest/api/3/issue/PROJ-1/transitions": {status: http.StatusBadRequest, body: `{"errorMessages":["blocked"]}`},
		}, "failed to transition issue"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			useRecordingRouter(t, tt.routes)
			transition := "Start"
			if tt.name == "unknown transition" {
				transition = "Archive"
			}
			updateIssueOpts = updateIssueOptions{issueKey: "PROJ-1", transition: transition}
			defer resetUpdateIssueOpts()
			if err := runUpdateIssue(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestUpdateIssueSprint(t *testing.T) {
	boards := buildBoardsResponse([]map[string]any{buildBoard(1, "B1", "scrum", "PROJ"), buildBoard(2, "B2", "scrum", "PROJ")}, true, 0, 50)

	t.Run("backlog", func(t *testing.T) {
		for _, value := range []string{"none", "Backlog"} {
			rr := useRecordingRouter(t, map[string]mockRoute{
				"POST /rest/agile/1.0/backlog/issue": {status: http.StatusNoContent},
			})
			out, err := captureStdout(t, func() error { return updateIssueSprint("PROJ-1", value) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(out, "Issue PROJ-1 moved to backlog") {
				t.Errorf("unexpected output %q", out)
			}
			req, _ := rr.find(http.MethodPost, "/rest/agile/1.0/backlog/issue")
			if formatAny(req.jsonBody(t)["issues"]) != "[PROJ-1]" {
				t.Errorf("unexpected body %s", req.Body)
			}
		}
	})

	t.Run("backlog error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		if err := updateIssueSprint("PROJ-1", "none"); err == nil || !strings.Contains(err.Error(), "failed to move issue to backlog") {
			t.Errorf("expected error, got %v", err)
		}
	})

	t.Run("by name across boards", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/agile/1.0/board":           {body: boards},
			"GET /rest/agile/1.0/board/1/sprint":  {body: buildSprintsResponse([]map[string]any{buildSprint(5, "Sprint 5", "active", "", "")}, true, 0, 50)},
			"GET /rest/agile/1.0/board/2/sprint":  {body: buildSprintsResponse([]map[string]any{buildSprint(5, "sprint 5", "active", "", "")}, true, 0, 50)},
			"POST /rest/agile/1.0/sprint/5/issue": {status: http.StatusNoContent},
		})
		out, err := captureStdout(t, func() error { return updateIssueSprint("PROJ-1", "SPRINT 5") })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Issue PROJ-1 moved to sprint 5") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodGet, "/rest/agile/1.0/board")
		if !strings.Contains(req.Query, "projectKeyOrId=PROJ") {
			t.Errorf("expected project filter, got %q", req.Query)
		}
	})

	t.Run("move error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		if err := updateIssueSprint("PROJ-1", "5"); err == nil || !strings.Contains(err.Error(), "failed to move issue to sprint") {
			t.Errorf("expected error, got %v", err)
		}
	})

	t.Run("unresolvable name", func(t *testing.T) {
		useRecordingRouter(t, nil)
		if err := updateIssueSprint("PROJ-1", "Sprint X"); err == nil || !strings.Contains(err.Error(), "failed to resolve sprint") {
			t.Errorf("expected error, got %v", err)
		}
	})
}

func TestLookupSprintByName(t *testing.T) {
	boards := buildBoardsResponse([]map[string]any{buildBoard(1, "B1", "scrum", "PROJ"), buildBoard(2, "B2", "kanban", "PROJ")}, true, 0, 50)

	tests := []struct {
		name    string
		routes  map[string]mockRoute
		sprint  string
		wantID  int
		wantErr string
	}{
		{
			name:    "boards lookup fails",
			sprint:  "S",
			wantErr: "failed to find boards for project PROJ",
		},
		{
			name:    "no boards",
			routes:  map[string]mockRoute{"GET /rest/agile/1.0/board": {body: buildBoardsResponse(nil, true, 0, 50)}},
			sprint:  "S",
			wantErr: "no boards found for project PROJ",
		},
		{
			name: "not found, board without sprints skipped",
			routes: map[string]mockRoute{
				"GET /rest/agile/1.0/board":          {body: boards},
				"GET /rest/agile/1.0/board/1/sprint": {body: buildSprintsResponse([]map[string]any{buildSprint(1, "Other", "active", "", "")}, true, 0, 50)},
			},
			sprint:  "S",
			wantErr: `sprint "S" not found in project PROJ`,
		},
		{
			name: "ambiguous",
			routes: map[string]mockRoute{
				"GET /rest/agile/1.0/board":          {body: boards},
				"GET /rest/agile/1.0/board/1/sprint": {body: buildSprintsResponse([]map[string]any{buildSprint(1, "S", "active", "", "")}, true, 0, 50)},
				"GET /rest/agile/1.0/board/2/sprint": {body: buildSprintsResponse([]map[string]any{buildSprint(2, "S", "future", "", "")}, true, 0, 50)},
			},
			sprint:  "S",
			wantErr: `multiple sprints named "S"`,
		},
		{
			name: "found",
			routes: map[string]mockRoute{
				"GET /rest/agile/1.0/board":          {body: boards},
				"GET /rest/agile/1.0/board/1/sprint": {body: buildSprintsResponse([]map[string]any{buildSprint(9, "Target", "active", "", "")}, true, 0, 50)},
				"GET /rest/agile/1.0/board/2/sprint": {body: `not json`},
			},
			sprint: "target",
			wantID: 9,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useRecordingRouter(t, tt.routes)
			id, err := lookupSprintByName("PROJ", tt.sprint)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil || id != tt.wantID {
				t.Errorf("got %d (err %v), want %d", id, err, tt.wantID)
			}
		})
	}
}

func TestGetBoardsAndSprintsPagination(t *testing.T) {
	useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		start := r.URL.Query().Get("startAt")
		switch r.URL.Path {
		case "/rest/agile/1.0/board":
			if start == "0" {
				_, _ = w.Write([]byte(buildBoardsResponse([]map[string]any{buildBoard(1, "A", "scrum", "")}, false, 0, 1)))
			} else {
				_, _ = w.Write([]byte(buildBoardsResponse([]map[string]any{buildBoard(2, "B", "scrum", "")}, true, 1, 1)))
			}
		case "/rest/agile/1.0/board/1/sprint":
			if start == "0" {
				_, _ = w.Write([]byte(buildSprintsResponse([]map[string]any{buildSprint(1, "S1", "closed", "", "")}, false, 0, 1)))
			} else {
				_, _ = w.Write([]byte(buildSprintsResponse([]map[string]any{buildSprint(2, "S2", "active", "", "")}, true, 1, 1)))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	client := newSoftwareClient()
	ctx := getSoftwareAuthContext()
	boards, err := getBoardsForProject(client, ctx, "PROJ")
	if err != nil || len(boards) != 2 {
		t.Fatalf("expected 2 boards, got %d (err %v)", len(boards), err)
	}
	sprints, err := getSprintsForBoard(client, ctx, 1)
	if err != nil || len(sprints) != 2 {
		t.Fatalf("expected 2 sprints, got %d (err %v)", len(sprints), err)
	}
	if _, err := getSprintsForBoard(client, ctx, 99); err == nil {
		t.Error("expected error for unknown board")
	}
}

func TestResolveUserAlias(t *testing.T) {
	if got, err := resolveUserAlias("acc-1"); err != nil || got != "acc-1" {
		t.Errorf("expected passthrough, got %q (err %v)", got, err)
	}

	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/myself": {body: `{"accountId":"me-1"}`}})
	if got, err := resolveUserAlias("me"); err != nil || got != "me-1" {
		t.Errorf("expected me-1, got %q (err %v)", got, err)
	}

	useRecordingRouter(t, nil)
	if _, err := resolveUserAlias("me"); err == nil || !strings.Contains(err.Error(), "failed to get current user") {
		t.Errorf("expected error, got %v", err)
	}
}

func TestGetFieldAllowedValues(t *testing.T) {
	t.Run("issue types fail", func(t *testing.T) {
		useRecordingRouter(t, nil)
		if _, err := getFieldAllowedValues(newClient(), getAuthContext(), "PROJ", "Task", "customfield_10001"); err == nil {
			t.Error("expected error")
		}
	})

	t.Run("unknown issue type", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issuetype": {body: `[{"id":"10","name":"Task"}]`}})
		values, err := getFieldAllowedValues(newClient(), getAuthContext(), "PROJ", "Epic", "customfield_10001")
		if err != nil || values != nil {
			t.Errorf("expected nil values, got %v (err %v)", values, err)
		}
	})

	t.Run("metadata error is not fatal", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issuetype": {body: `[{"id":"10","name":"Task"}]`}})
		values, err := getFieldAllowedValues(newClient(), getAuthContext(), "PROJ", "task", "customfield_10001")
		if err != nil || values != nil {
			t.Errorf("expected nil values, got %v (err %v)", values, err)
		}
	})

	t.Run("paginates results", func(t *testing.T) {
		var starts []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/rest/api/3/issuetype" {
				_, _ = w.Write([]byte(`[{"id":"10","name":"Task"}]`))
				return
			}
			starts = append(starts, r.URL.Query().Get("startAt"))
			field := func(id string) map[string]any {
				return map[string]any{"fieldId": id, "key": id, "name": id, "operations": []string{}, "required": false,
					"schema": map[string]any{"type": "option"}, "allowedValues": []any{map[string]any{"id": "1", "value": id}}}
			}
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(toJSON(t, map[string]any{"total": 2, "results": []any{field("customfield_1")}})))
				return
			}
			_, _ = w.Write([]byte(toJSON(t, map[string]any{"total": 2, "fields": []any{field("customfield_2")}})))
		})
		values, err := getFieldAllowedValues(newClient(), getAuthContext(), "PROJ", "Task", "customfield_2")
		if err != nil || len(values) != 1 {
			t.Fatalf("expected one allowed value, got %v (err %v)", values, err)
		}
		if strings.Join(starts, ",") != "0,1" {
			t.Errorf("unexpected startAt sequence %v", starts)
		}

		values, err = getFieldAllowedValues(newClient(), getAuthContext(), "PROJ", "Task", "customfield_missing")
		if err != nil || values != nil {
			t.Errorf("expected nil for missing field, got %v (err %v)", values, err)
		}
	})
}

func TestEnrichFieldInfoWithAllowedValues(t *testing.T) {
	useRecordingRouter(t, map[string]mockRoute{
		"GET /rest/api/3/issuetype":                           {body: `[{"id":"10","name":"Task"}]`},
		"GET /rest/api/3/issue/createmeta/PROJ/issuetypes/10": {body: createMetaJSON(t)},
	})

	text := customFieldInfo{id: "customfield_10001", schemaType: "string"}
	enrichFieldInfoWithAllowedValues(newClient(), getAuthContext(), &text, "PROJ", "Task")
	if text.allowedValues != nil {
		t.Errorf("expected no allowed values for text field, got %v", text.allowedValues)
	}

	option := customFieldInfo{id: "customfield_10001", custom: "com.atlassian.jira.plugin.system.customfieldtypes:multiselect"}
	enrichFieldInfoWithAllowedValues(newClient(), getAuthContext(), &option, "PROJ", "Task")
	if len(option.allowedValues) != 2 {
		t.Errorf("expected 2 allowed values, got %v", option.allowedValues)
	}
}

func TestGetCustomFieldInfoMap(t *testing.T) {
	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/field": {body: customFieldsJSON(t)}})
	m, err := getCustomFieldInfoMap(newClient(), getAuthContext())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m) != 3 {
		t.Fatalf("expected 3 custom fields, got %d", len(m))
	}
	info := m["customfield_10002"]
	if info.name != "Story Points" || info.schemaType != "number" || !strings.HasSuffix(info.custom, ":float") {
		t.Errorf("unexpected info %+v", info)
	}
}
