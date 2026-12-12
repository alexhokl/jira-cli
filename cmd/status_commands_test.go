package cmd

import (
	"net/http"
	"strings"
	"testing"
)

func TestRunCreateStatus(t *testing.T) {
	t.Run("invalid category", func(t *testing.T) {
		rr := useRecordingRouter(t, nil)
		createStatusOpts = createStatusOptions{name: "Review", category: "WIP"}
		defer func() { createStatusOpts = createStatusOptions{} }()

		err := runCreateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), `invalid category "WIP"`) {
			t.Fatalf("expected invalid category error, got %v", err)
		}
		if len(rr.requests) != 0 {
			t.Errorf("expected no requests, got %d", len(rr.requests))
		}
	})

	t.Run("global scope", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/statuses": {body: `[{"id":"10100","name":"Review","statusCategory":"IN_PROGRESS"}]`},
		})
		createStatusOpts = createStatusOptions{name: "Review", category: "IN_PROGRESS", description: "Under review"}
		defer func() { createStatusOpts = createStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, `Status "Review" has been created with ID 10100`) {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/statuses")
		body := req.jsonBody(t)
		scope := body["scope"].(map[string]any)
		if scope["type"] != "GLOBAL" {
			t.Errorf("expected GLOBAL scope, got %v", scope)
		}
		statuses := body["statuses"].([]any)
		status := statuses[0].(map[string]any)
		if status["name"] != "Review" || status["statusCategory"] != "IN_PROGRESS" || status["description"] != "Under review" {
			t.Errorf("unexpected status payload %v", status)
		}
	})

	t.Run("project scope", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/project/PROJ": {body: `{"id":"10000","key":"PROJ"}`},
			"POST /rest/api/3/statuses":    {body: `[]`},
		})
		createStatusOpts = createStatusOptions{name: "Done-ish", category: "DONE", project: "PROJ"}
		defer func() { createStatusOpts = createStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Status has been created") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/statuses")
		scope := req.jsonBody(t)["scope"].(map[string]any)
		if scope["type"] != "PROJECT" {
			t.Errorf("expected PROJECT scope, got %v", scope)
		}
		if project, _ := scope["project"].(map[string]any); project["id"] != "10000" {
			t.Errorf("expected project id 10000, got %v", scope["project"])
		}
	})

	t.Run("project lookup fails", func(t *testing.T) {
		useRecordingRouter(t, nil)
		createStatusOpts = createStatusOptions{name: "X", category: "TODO", project: "NOPE"}
		defer func() { createStatusOpts = createStatusOptions{} }()
		err := runCreateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to get project") {
			t.Fatalf("expected project error, got %v", err)
		}
	})

	t.Run("create fails with body", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/statuses": {status: http.StatusBadRequest, body: `{"errorMessages":["duplicate name"]}`},
		})
		createStatusOpts = createStatusOptions{name: "X", category: "TODO"}
		defer func() { createStatusOpts = createStatusOptions{} }()
		err := runCreateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "duplicate name") {
			t.Fatalf("expected error with body, got %v", err)
		}
	})
}

func TestRunUpdateStatus(t *testing.T) {
	current := `[{"id":"3","name":"In Progress","statusCategory":"IN_PROGRESS","description":"old"}]`

	t.Run("no fields", func(t *testing.T) {
		updateStatusOpts = updateStatusOptions{id: "3"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()
		err := runUpdateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "at least one of") {
			t.Fatalf("expected validation error, got %v", err)
		}
	})

	t.Run("invalid category", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateStatusOpts = updateStatusOptions{id: "3", category: "bad"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()
		err := runUpdateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "invalid category") {
			t.Fatalf("expected invalid category error, got %v", err)
		}
	})

	t.Run("keeps unchanged fields", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: current},
			"PUT /rest/api/3/statuses": {status: http.StatusNoContent},
		})
		updateStatusOpts = updateStatusOptions{id: "3", name: "Doing"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runUpdateStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Status 3 has been updated") {
			t.Errorf("unexpected output %q", out)
		}
		get, _ := rr.find(http.MethodGet, "/rest/api/3/statuses")
		if !strings.Contains(get.Query, "id=3") {
			t.Errorf("expected id=3 query, got %q", get.Query)
		}
		put, _ := rr.find(http.MethodPut, "/rest/api/3/statuses")
		status := put.jsonBody(t)["statuses"].([]any)[0].(map[string]any)
		if status["id"] != "3" || status["name"] != "Doing" || status["statusCategory"] != "IN_PROGRESS" || status["description"] != "old" {
			t.Errorf("unexpected update payload %v", status)
		}
	})

	t.Run("overrides category and description", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: current},
			"PUT /rest/api/3/statuses": {status: http.StatusNoContent},
		})
		updateStatusOpts = updateStatusOptions{id: "3", category: "DONE", description: "new"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()

		if _, err := captureStdout(t, func() error { return runUpdateStatus(nil, nil) }); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		put, _ := rr.find(http.MethodPut, "/rest/api/3/statuses")
		status := put.jsonBody(t)["statuses"].([]any)[0].(map[string]any)
		if status["name"] != "In Progress" || status["statusCategory"] != "DONE" || status["description"] != "new" {
			t.Errorf("unexpected update payload %v", status)
		}
	})

	t.Run("not found", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: `[]`},
		})
		updateStatusOpts = updateStatusOptions{id: "99", name: "x"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()
		err := runUpdateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "status with ID 99 not found") {
			t.Fatalf("expected not found error, got %v", err)
		}
	})

	t.Run("get fails", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateStatusOpts = updateStatusOptions{id: "99", name: "x"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()
		err := runUpdateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to get status") {
			t.Fatalf("expected get error, got %v", err)
		}
	})

	t.Run("put fails", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: current},
			"PUT /rest/api/3/statuses": {status: http.StatusBadRequest, body: `{"errorMessages":["nope"]}`},
		})
		updateStatusOpts = updateStatusOptions{id: "3", name: "x"}
		defer func() { updateStatusOpts = updateStatusOptions{} }()
		err := runUpdateStatus(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "nope") {
			t.Fatalf("expected error with body, got %v", err)
		}
	})
}

func TestRunGetStatus(t *testing.T) {
	t.Run("project scoped", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses":      {body: `[{"id":"3","name":"Doing","statusCategory":"IN_PROGRESS","description":"Work","scope":{"type":"PROJECT","project":{"id":"10000"}}}]`},
			"GET /rest/api/3/project/10000": {body: `{"id":"10000","key":"PROJ"}`},
		})
		getStatusOpts.id = "3"
		defer func() { getStatusOpts.id = "" }()

		out, err := captureStdout(t, func() error { return runGetStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"ID: 3", "Name: Doing", "Category: IN_PROGRESS", "Scope: PROJECT", "Project: PROJ", "Description: Work"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("project lookup fails falls back to id", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: `[{"id":"3","name":"Doing","statusCategory":"IN_PROGRESS","scope":{"type":"PROJECT","project":{"id":"10000"}}}]`},
		})
		getStatusOpts.id = "3"
		defer func() { getStatusOpts.id = "" }()

		out, err := captureStdout(t, func() error { return runGetStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Project ID: 10000") {
			t.Errorf("expected project id fallback, got:\n%s", out)
		}
	})

	t.Run("no scope", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: `[{"id":"1","name":"To Do","statusCategory":"TODO"}]`},
		})
		getStatusOpts.id = "1"
		defer func() { getStatusOpts.id = "" }()

		out, err := captureStdout(t, func() error { return runGetStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Scope: GLOBAL") || strings.Contains(out, "Description:") {
			t.Errorf("unexpected output:\n%s", out)
		}
	})

	t.Run("not found", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses": {body: `[]`},
		})
		getStatusOpts.id = "1"
		defer func() { getStatusOpts.id = "" }()
		if err := runGetStatus(nil, nil); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("expected not found error, got %v", err)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		getStatusOpts.id = "1"
		defer func() { getStatusOpts.id = "" }()
		if err := runGetStatus(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get status") {
			t.Fatalf("expected error, got %v", err)
		}
	})
}

func TestRunDeleteStatus(t *testing.T) {
	rr := useRecordingRouter(t, map[string]mockRoute{
		"DELETE /rest/api/3/statuses": {status: http.StatusNoContent},
	})
	deleteStatusOpts.id = "5"
	defer func() { deleteStatusOpts.id = "" }()

	out, err := captureStdout(t, func() error { return runDeleteStatus(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Status 5 has been deleted") {
		t.Errorf("unexpected output %q", out)
	}
	req, _ := rr.find(http.MethodDelete, "/rest/api/3/statuses")
	if !strings.Contains(req.Query, "id=5") {
		t.Errorf("expected id=5 query, got %q", req.Query)
	}

	rr.routes["DELETE /rest/api/3/statuses"] = mockRoute{status: http.StatusConflict, body: `{"errorMessages":["in use"]}`}
	err = runDeleteStatus(nil, nil)
	if err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("expected error with body, got %v", err)
	}
}

func TestRunDeleteIssueType(t *testing.T) {
	t.Run("without alternative", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"DELETE /rest/api/3/issuetype/10001": {status: http.StatusNoContent},
		})
		deleteIssueTypeOpts = deleteIssueTypeOptions{id: "10001"}
		defer func() { deleteIssueTypeOpts = deleteIssueTypeOptions{} }()

		out, err := captureStdout(t, func() error { return runDeleteIssueType(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Issue type 10001 has been deleted") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodDelete, "/rest/api/3/issuetype/10001")
		if strings.Contains(req.Query, "alternativeIssueTypeId") {
			t.Errorf("did not expect alternative in query %q", req.Query)
		}
	})

	t.Run("with alternative", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"DELETE /rest/api/3/issuetype/10001": {status: http.StatusNoContent},
		})
		deleteIssueTypeOpts = deleteIssueTypeOptions{id: "10001", alternativeId: "10002"}
		defer func() { deleteIssueTypeOpts = deleteIssueTypeOptions{} }()

		out, err := captureStdout(t, func() error { return runDeleteIssueType(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "migrated to issue type 10002") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodDelete, "/rest/api/3/issuetype/10001")
		if !strings.Contains(req.Query, "alternativeIssueTypeId=10002") {
			t.Errorf("expected alternative in query, got %q", req.Query)
		}
	})

	errorCases := []struct {
		name        string
		alternative string
		wantHint    bool
	}{
		{"error suggests alternative", "", true},
		{"error with alternative", "10002", false},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			useRecordingRouter(t, map[string]mockRoute{
				"DELETE /rest/api/3/issuetype/10001": {status: http.StatusBadRequest, body: `{"errorMessages":["in use"]}`},
			})
			deleteIssueTypeOpts = deleteIssueTypeOptions{id: "10001", alternativeId: tt.alternative}
			defer func() { deleteIssueTypeOpts = deleteIssueTypeOptions{} }()

			err := runDeleteIssueType(nil, nil)
			if err == nil || !strings.Contains(err.Error(), "in use") {
				t.Fatalf("expected error with body, got %v", err)
			}
			if got := strings.Contains(err.Error(), "--alternative"); got != tt.wantHint {
				t.Errorf("hint present = %v, want %v: %v", got, tt.wantHint, err)
			}
		})
	}
}

func TestRunDeleteProject(t *testing.T) {
	tests := []struct {
		name      string
		permanent bool
		wantUndo  string
		wantOut   string
	}{
		{"recycle bin", false, "enableUndo=true", "moved to the recycle bin"},
		{"permanent", true, "enableUndo=false", "permanently deleted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := useRecordingRouter(t, map[string]mockRoute{
				"DELETE /rest/api/3/project/PROJ": {status: http.StatusNoContent},
			})
			deleteProjectOpts = deleteProjectOptions{projectKey: "PROJ", enableUndo: tt.permanent}
			defer func() { deleteProjectOpts = deleteProjectOptions{} }()

			out, err := captureStdout(t, func() error { return runDeleteProject(nil, nil) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(out, tt.wantOut) {
				t.Errorf("unexpected output %q", out)
			}
			req, _ := rr.find(http.MethodDelete, "/rest/api/3/project/PROJ")
			if !strings.Contains(req.Query, tt.wantUndo) {
				t.Errorf("expected %q in query %q", tt.wantUndo, req.Query)
			}
		})
	}

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		deleteProjectOpts = deleteProjectOptions{projectKey: "NOPE"}
		defer func() { deleteProjectOpts = deleteProjectOptions{} }()
		if err := runDeleteProject(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRunGetWorkflow(t *testing.T) {
	response := `{
		"statuses": [
			{"statusReference":"s1","name":"To Do","statusCategory":"TODO"},
			{"statusReference":"s2","name":"Done","statusCategory":"DONE"},
			{"statusReference":"s3","name":"Plain"}
		],
		"workflows": [{
			"name":"Software Flow",
			"description":"Default flow",
			"statuses":[{"statusReference":"s1"},{"statusReference":"s2"},{"statusReference":"s3"},{"statusReference":"unknown"}],
			"transitions":[
				{"name":"Finish","toStatusReference":"s2","links":[{"fromStatusReference":"s1"},{"fromStatusReference":"other"}]},
				{"name":"Reopen","toStatusReference":"s1"},
				{"name":"Elsewhere","toStatusReference":"zz"}
			]
		}]
	}`

	t.Run("success", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/workflows": {body: response},
		})
		getWorkflowOpts.name = "Software Flow"
		defer func() { getWorkflowOpts.name = "" }()

		out, err := captureStdout(t, func() error { return runGetWorkflow(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{
			"Software Flow",
			"-------------",
			"Default flow",
			"Statuses:",
			"To Do [TODO]",
			"Done [DONE]",
			"  Plain\n",
			"  unknown\n",
			"Transitions:",
			"Finish: To Do, other → Done",
			"Reopen: Any Status → To Do",
			"Elsewhere: Any Status → zz",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/workflows")
		names, _ := req.jsonBody(t)["workflowNames"].([]any)
		if len(names) != 1 || names[0] != "Software Flow" {
			t.Errorf("expected workflowNames [Software Flow], got %v", names)
		}
	})

	t.Run("not found", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/workflows": {body: `{"workflows":[],"statuses":[]}`},
		})
		getWorkflowOpts.name = "Missing"
		defer func() { getWorkflowOpts.name = "" }()
		err := runGetWorkflow(nil, nil)
		if err == nil || !strings.Contains(err.Error(), `workflow "Missing" not found`) {
			t.Fatalf("expected not found error, got %v", err)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		getWorkflowOpts.name = "x"
		defer func() { getWorkflowOpts.name = "" }()
		if err := runGetWorkflow(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get workflow") {
			t.Fatalf("expected error, got %v", err)
		}
	})
}
