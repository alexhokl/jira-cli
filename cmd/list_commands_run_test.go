package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRunListBoards(t *testing.T) {
	page := func(startAt int, isLast bool, boards ...map[string]any) string {
		return buildBoardsResponse(boards, isLast, int64(startAt), 2)
	}

	t.Run("paginates and filters by type", func(t *testing.T) {
		var queries []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			queries = append(queries, r.URL.RawQuery)
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(page(0, false, buildBoard(1, "Alpha", "scrum", "ALP"), buildBoard(2, "Beta", "kanban", ""))))
				return
			}
			_, _ = w.Write([]byte(page(2, true, buildBoard(3, "Gamma", "scrum", ""))))
		})
		listBoardsOpts = listBoardsOptions{name: "a", projectKeyOrId: "ALP", boardType: "scrum", includePrivate: true, orderByName: true}
		defer func() { listBoardsOpts = listBoardsOptions{} }()

		out, err := captureStdout(t, func() error { return runListBoards(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(queries) != 2 {
			t.Fatalf("expected 2 requests, got %d", len(queries))
		}
		for _, want := range []string{"name=a", "projectKeyOrId=ALP", "includePrivate=true", "orderBy=name"} {
			if !strings.Contains(queries[0], want) {
				t.Errorf("expected %q in query %q", want, queries[0])
			}
		}
		if !strings.Contains(queries[1], "startAt=2") {
			t.Errorf("expected second page startAt=2, got %q", queries[1])
		}
		if !strings.Contains(out, "1 Alpha scrum [ALP]") || !strings.Contains(out, "3 Gamma scrum\n") || strings.Contains(out, "Beta") {
			t.Errorf("unexpected output:\n%s", out)
		}
	})

	t.Run("max results and json", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, page(0, false, buildBoard(1, "Alpha", "scrum", "ALP"), buildBoard(2, "Beta", "kanban", ""))))
		listBoardsOpts = listBoardsOptions{maxResults: 1, format: "json"}
		defer func() { listBoardsOpts = listBoardsOptions{} }()

		out, err := captureStdout(t, func() error { return runListBoards(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []boardOutput
		if err := json.Unmarshal([]byte(out), &items); err != nil {
			t.Fatalf("invalid JSON %q: %v", out, err)
		}
		if len(items) != 1 || items[0].Name != "Alpha" || items[0].ProjectKey != "ALP" {
			t.Errorf("unexpected items %+v", items)
		}
	})

	t.Run("empty", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, page(0, true)))
		listBoardsOpts = listBoardsOptions{}
		out, err := captureStdout(t, func() error { return runListBoards(nil, nil) })
		if err != nil || !strings.Contains(out, "No boards found") {
			t.Errorf("expected no boards message, got %q (err %v)", out, err)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusUnauthorized, buildErrorResponse("unauthorized", 401)))
		listBoardsOpts = listBoardsOptions{}
		if err := runListBoards(nil, nil); err == nil || !strings.Contains(err.Error(), "unauthorized") {
			t.Errorf("expected error with body, got %v", err)
		}
	})
}

func TestRunListIssueTransitions(t *testing.T) {
	transitions := `{"transitions":[
		{"id":"11","name":"Start","to":{"name":"In Progress","statusCategory":{"name":"In Progress"}}},
		{"id":"21","name":"Finish","to":{"name":"Done"}}
	]}`

	t.Run("table", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1":             {body: buildIssueResponse("PROJ-1", "s", "To Do", "High", "Task")},
			"GET /rest/api/3/issue/PROJ-1/transitions": {body: transitions},
		})
		listIssueTransitionsOpts = listIssueTransitionsOptions{id: "PROJ-1"}
		defer func() { listIssueTransitionsOpts = listIssueTransitionsOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssueTransitions(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"Issue: PROJ-1", "Current Status: To Do", "Available Transitions:", "ID  NAME", "11  Start", "In Progress", "21  Finish", "Found 2 available transitions"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1":             {body: `{"key":"PROJ-1","fields":{}}`},
			"GET /rest/api/3/issue/PROJ-1/transitions": {body: transitions},
		})
		listIssueTransitionsOpts = listIssueTransitionsOptions{id: "PROJ-1", format: "json"}
		defer func() { listIssueTransitionsOpts = listIssueTransitionsOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssueTransitions(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []issueTransitionInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(items) != 2 || items[0].Category != "In Progress" || items[1].ToStatus != "Done" || items[1].Category != "" {
			t.Errorf("unexpected items %+v", items)
		}
	})

	t.Run("no transitions", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1":             {body: `{"key":"PROJ-1","fields":{}}`},
			"GET /rest/api/3/issue/PROJ-1/transitions": {body: `{"transitions":[]}`},
		})
		listIssueTransitionsOpts = listIssueTransitionsOptions{id: "PROJ-1"}
		defer func() { listIssueTransitionsOpts = listIssueTransitionsOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssueTransitions(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Current Status: Unknown") || !strings.Contains(out, "No transitions available") {
			t.Errorf("unexpected output:\n%s", out)
		}
	})

	t.Run("issue error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		listIssueTransitionsOpts = listIssueTransitionsOptions{id: "PROJ-1"}
		defer func() { listIssueTransitionsOpts = listIssueTransitionsOptions{} }()
		if err := runListIssueTransitions(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get issue") {
			t.Errorf("expected issue error, got %v", err)
		}
	})

	t.Run("transitions error", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1": {body: `{"key":"PROJ-1","fields":{}}`},
		})
		listIssueTransitionsOpts = listIssueTransitionsOptions{id: "PROJ-1"}
		defer func() { listIssueTransitionsOpts = listIssueTransitionsOptions{} }()
		if err := runListIssueTransitions(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get transitions") {
			t.Errorf("expected transitions error, got %v", err)
		}
	})
}

func TestRunListIssueTypes(t *testing.T) {
	longDesc := strings.Repeat("d", 60)

	t.Run("all types", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issuetype": {body: `[
				{"id":"1","name":"Bug","description":"` + longDesc + `","subtask":false},
				{"id":"2","name":"Sub-task","subtask":true,"scope":{"type":"PROJECT","project":{"id":"10000","key":"PROJ"}}}
			]`},
		})
		listIssueTypesOpts = listIssueTypesOptions{}

		out, err := captureStdout(t, func() error { return runListIssueTypes(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"ID", "(global)", "No", "Yes", "PROJ", strings.Repeat("d", 47) + "...", "Found 2 issue types"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		if strings.Contains(out, longDesc) {
			t.Error("expected long description to be truncated")
		}
	})

	t.Run("project json", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/project/PROJ":      {body: `{"id":"10000","key":"PROJ"}`},
			"GET /rest/api/3/issuetype/project": {body: `[{"id":"3","name":"Story","subtask":false}]`},
		})
		listIssueTypesOpts = listIssueTypesOptions{project: "PROJ", format: "json"}
		defer func() { listIssueTypesOpts = listIssueTypesOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssueTypes(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []issueTypeInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(items) != 1 || items[0].Project != "PROJ" || items[0].Name != "Story" {
			t.Errorf("unexpected items %+v", items)
		}
		req, _ := rr.find(http.MethodGet, "/rest/api/3/issuetype/project")
		if !strings.Contains(req.Query, "projectId=10000") {
			t.Errorf("expected projectId query, got %q", req.Query)
		}
	})

	t.Run("project with non numeric id", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/project/PROJ": {body: `{"id":"abc","key":"PROJ"}`},
		})
		listIssueTypesOpts = listIssueTypesOptions{project: "PROJ"}
		defer func() { listIssueTypesOpts = listIssueTypesOptions{} }()
		if err := runListIssueTypes(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to parse project ID") {
			t.Errorf("expected parse error, got %v", err)
		}
	})

	t.Run("errors", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/project/PROJ": {body: `{"id":"1","key":"PROJ"}`},
		})
		for _, opts := range []listIssueTypesOptions{{}, {project: "PROJ"}, {project: "NOPE"}} {
			listIssueTypesOpts = opts
			if err := runListIssueTypes(nil, nil); err == nil {
				t.Errorf("expected error for %+v", opts)
			}
		}
		listIssueTypesOpts = listIssueTypesOptions{}
	})

	t.Run("empty", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issuetype": {body: `[]`}})
		listIssueTypesOpts = listIssueTypesOptions{}
		out, err := captureStdout(t, func() error { return runListIssueTypes(nil, nil) })
		if err != nil || !strings.Contains(out, "No issue types found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})
}

func TestRunListLabels(t *testing.T) {
	t.Run("paginates", func(t *testing.T) {
		var starts []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			starts = append(starts, r.URL.Query().Get("startAt"))
			if r.URL.Query().Get("maxResults") != "1000" {
				t.Errorf("expected maxResults=1000, got %q", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(buildLabelsResponse([]string{"a", "b"}, false, 0, 2, 3)))
				return
			}
			_, _ = w.Write([]byte(buildLabelsResponse([]string{"c"}, true, 2, 2, 3)))
		})
		listLabelsOpts = listLabelsOptions{}

		out, err := captureStdout(t, func() error { return runListLabels(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "a\nb\nc\n" {
			t.Errorf("unexpected output %q", out)
		}
		if strings.Join(starts, ",") != "0,2" {
			t.Errorf("unexpected startAt sequence %v", starts)
		}
	})

	t.Run("max results json", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, buildLabelsResponse([]string{"a", "b", "c"}, false, 0, 3, 10)))
		listLabelsOpts = listLabelsOptions{maxResults: 2, format: "json"}
		defer func() { listLabelsOpts = listLabelsOptions{} }()

		out, err := captureStdout(t, func() error { return runListLabels(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var labels []string
		if err := json.Unmarshal([]byte(out), &labels); err != nil || len(labels) != 2 {
			t.Errorf("unexpected output %q (err %v)", out, err)
		}
	})

	t.Run("empty and error", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, buildLabelsResponse(nil, true, 0, 0, 0)))
		listLabelsOpts = listLabelsOptions{}
		out, err := captureStdout(t, func() error { return runListLabels(nil, nil) })
		if err != nil || !strings.Contains(out, "No labels found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useMockServer(t, mockJSONHandler(http.StatusInternalServerError, buildErrorResponse("boom", 500)))
		if err := runListLabels(nil, nil); err == nil {
			t.Error("expected error")
		}
	})
}

func TestRunListLinkTypes(t *testing.T) {
	body := `{"issueLinkTypes":[{"name":"Blocks","inward":"is blocked by","outward":"blocks"}]}`

	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issueLinkType": {body: body}})
	listLinkTypesOpts.format = ""
	out, err := captureStdout(t, func() error { return runListLinkTypes(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Blocks (inward: is blocked by, outward: blocks)") {
		t.Errorf("unexpected output %q", out)
	}

	listLinkTypesOpts.format = "json"
	defer func() { listLinkTypesOpts.format = "" }()
	out, err = captureStdout(t, func() error { return runListLinkTypes(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var items []linkTypeOutput
	if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 1 || items[0].Outward != "blocks" {
		t.Errorf("unexpected JSON %q (err %v)", out, err)
	}

	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issueLinkType": {body: `{"issueLinkTypes":[]}`}})
	out, err = captureStdout(t, func() error { return runListLinkTypes(nil, nil) })
	if err != nil || !strings.Contains(out, "No link types found") {
		t.Errorf("unexpected %q (err %v)", out, err)
	}

	useRecordingRouter(t, nil)
	if err := runListLinkTypes(nil, nil); err == nil {
		t.Error("expected error")
	}
}

func TestRunListProjects(t *testing.T) {
	t.Run("paginates with query", func(t *testing.T) {
		var queries []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			queries = append(queries, r.URL.RawQuery)
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(buildProjectsResponse([]map[string]any{buildProject("A", "Alpha", "software")}, false, 0, 1, 2)))
				return
			}
			_, _ = w.Write([]byte(buildProjectsResponse([]map[string]any{buildProject("B", "Beta", "business")}, true, 1, 1, 2)))
		})
		listProjectsOpts = listProjectsOptions{query: "a", orderBy: "name"}
		defer func() { listProjectsOpts = listProjectsOptions{} }()

		out, err := captureStdout(t, func() error { return runListProjects(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "A Alpha software\nB Beta business\n" {
			t.Errorf("unexpected output %q", out)
		}
		if len(queries) != 2 || !strings.Contains(queries[0], "query=a") || !strings.Contains(queries[0], "orderBy=name") || !strings.Contains(queries[1], "startAt=1") {
			t.Errorf("unexpected queries %v", queries)
		}
	})

	t.Run("max results json", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, buildProjectsResponse([]map[string]any{buildProject("A", "Alpha", "software"), buildProject("B", "Beta", "software")}, false, 0, 2, 5)))
		listProjectsOpts = listProjectsOptions{maxResults: 1, format: "json"}
		defer func() { listProjectsOpts = listProjectsOptions{} }()

		out, err := captureStdout(t, func() error { return runListProjects(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []projectOutput
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 1 || items[0].Key != "A" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("empty and error", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, buildProjectsResponse(nil, true, 0, 0, 0)))
		listProjectsOpts = listProjectsOptions{}
		out, err := captureStdout(t, func() error { return runListProjects(nil, nil) })
		if err != nil || !strings.Contains(out, "No projects found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useMockServer(t, mockJSONHandler(http.StatusForbidden, buildErrorResponse("forbidden", 403)))
		if err := runListProjects(nil, nil); err == nil {
			t.Error("expected error")
		}
	})
}

func TestRunListSprints(t *testing.T) {
	sprints := []map[string]any{
		buildSprint(1, "S1", "closed", "2024-01-01T00:00:00.000Z", "2024-01-14T00:00:00.000Z"),
		buildSprint(2, "S2", "active", "2024-01-15T00:00:00.000Z", "2024-01-28T00:00:00.000Z"),
		buildSprint(3, "S3", "future", "", ""),
	}

	t.Run("paginates and filters by state", func(t *testing.T) {
		var starts []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/rest/agile/1.0/board/5/sprint" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			starts = append(starts, r.URL.Query().Get("startAt"))
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(buildSprintsResponse(sprints[:2], false, 0, 2)))
				return
			}
			_, _ = w.Write([]byte(buildSprintsResponse(sprints[2:], true, 2, 2)))
		})
		listSprintsOpts = listSprintsOptions{boardId: 5, state: []string{"active", " future"}}
		defer func() { listSprintsOpts = listSprintsOptions{} }()

		out, err := captureStdout(t, func() error { return runListSprints(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(out, "S1") || !strings.Contains(out, "2 S2 active (") || !strings.Contains(out, "3 S3 future\n") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if strings.Join(starts, ",") != "0,2" {
			t.Errorf("unexpected startAt sequence %v", starts)
		}
	})

	t.Run("max results json", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, buildSprintsResponse(sprints, false, 0, 3)))
		listSprintsOpts = listSprintsOptions{boardId: 5, maxResults: 2, format: "json"}
		defer func() { listSprintsOpts = listSprintsOptions{} }()

		out, err := captureStdout(t, func() error { return runListSprints(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []sprintOutput
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[0].StartDate == "" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("empty, bad json and error", func(t *testing.T) {
		useMockServer(t, mockJSONHandler(http.StatusOK, buildSprintsResponse(nil, true, 0, 50)))
		listSprintsOpts = listSprintsOptions{boardId: 5}
		defer func() { listSprintsOpts = listSprintsOptions{} }()
		out, err := captureStdout(t, func() error { return runListSprints(nil, nil) })
		if err != nil || !strings.Contains(out, "No sprints found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useMockServer(t, mockJSONHandler(http.StatusOK, `{"values": "nope"}`))
		if err := runListSprints(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to parse") {
			t.Errorf("expected parse error, got %v", err)
		}

		useMockServer(t, mockJSONHandler(http.StatusNotFound, buildErrorResponse("no board", 404)))
		if err := runListSprints(nil, nil); err == nil {
			t.Error("expected error")
		}
	})
}

func TestRunListStatus(t *testing.T) {
	longDesc := strings.Repeat("x", 50)
	statuses := []map[string]any{
		buildStatus("2", "zeta", "DONE", longDesc),
		buildStatus("1", "Alpha", "TODO", "first"),
	}
	statuses[1]["scope"] = map[string]any{"type": "PROJECT", "project": map[string]any{"id": "10000"}}
	statuses[0]["scope"] = map[string]any{"type": "PROJECT", "project": map[string]any{"id": "20000"}}

	t.Run("table with project filter", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/project/PROJ":    {body: `{"id":"10000","key":"PROJ"}`},
			"GET /rest/api/3/project":         {body: `[{"id":"10000","key":"PROJ"}]`},
			"GET /rest/api/3/statuses/search": {body: buildStatusesResponse(statuses, true, 0, 50, 2)},
		})
		listStatusOpts = listStatusOptions{project: "PROJ", query: "a", category: "TODO"}
		defer func() { listStatusOpts = listStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runListStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		alpha := strings.Index(out, "Alpha")
		zeta := strings.Index(out, "zeta")
		if alpha < 0 || zeta < 0 || alpha > zeta {
			t.Errorf("expected statuses sorted case-insensitively:\n%s", out)
		}
		for _, want := range []string{"PROJ", "20000", strings.Repeat("x", 37) + "...", "Found 2 statuses"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		req, _ := rr.find(http.MethodGet, "/rest/api/3/statuses/search")
		for _, want := range []string{"searchString=a", "statusCategory=TODO", "projectId=10000"} {
			if !strings.Contains(req.Query, want) {
				t.Errorf("expected %q in query %q", want, req.Query)
			}
		}
	})

	t.Run("pagination max results json", func(t *testing.T) {
		var calls int
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/rest/api/3/project" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			calls++
			_, _ = w.Write([]byte(buildStatusesResponse([]map[string]any{buildStatus(fmt.Sprint(calls), fmt.Sprintf("S%d", calls), "TODO", "")}, false, int64(calls-1), 1, 10)))
		})
		listStatusOpts = listStatusOptions{maxResults: 2, format: "json"}
		defer func() { listStatusOpts = listStatusOptions{} }()

		out, err := captureStdout(t, func() error { return runListStatus(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []statusInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[0].Scope != "GLOBAL" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("empty", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/statuses/search": {body: buildStatusesResponse(nil, true, 0, 50, 0)},
		})
		listStatusOpts = listStatusOptions{}
		out, err := captureStdout(t, func() error { return runListStatus(nil, nil) })
		if err != nil || !strings.Contains(out, "No statuses found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	t.Run("errors", func(t *testing.T) {
		useRecordingRouter(t, nil)
		listStatusOpts = listStatusOptions{project: "NOPE"}
		if err := runListStatus(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get project") {
			t.Errorf("expected project error, got %v", err)
		}
		listStatusOpts = listStatusOptions{}
		if err := runListStatus(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get statuses") {
			t.Errorf("expected statuses error, got %v", err)
		}
	})
}

func TestRunListUsers(t *testing.T) {
	users := `[
		{"accountId":"1","displayName":"Ann","emailAddress":"ann@example.com","accountType":"atlassian","active":true},
		{"accountId":"2","displayName":"Bot","accountType":"app","active":true},
		{"accountId":"3","displayName":"Old","accountType":"atlassian","active":false}
	]`

	t.Run("invalid filters", func(t *testing.T) {
		for _, opts := range []listUsersOptions{{state: "zombie"}, {kind: "robot"}} {
			listUsersOpts = opts
			if err := runListUsers(nil, nil); err == nil || !strings.Contains(err.Error(), "invalid") {
				t.Errorf("expected validation error for %+v, got %v", opts, err)
			}
		}
		listUsersOpts = listUsersOptions{}
	})

	tests := []struct {
		name    string
		opts    listUsersOptions
		want    []string
		notWant []string
	}{
		{"all", listUsersOptions{}, []string{"Ann <ann@example.com> [atlassian] (active)", "Bot [app] (active)", "Old [atlassian] (inactive)"}, nil},
		{"active", listUsersOptions{state: "active"}, []string{"Ann", "Bot"}, []string{"Old"}},
		{"inactive", listUsersOptions{state: "inactive"}, []string{"Old"}, []string{"Ann", "Bot"}},
		{"kind app", listUsersOptions{kind: "app"}, []string{"Bot"}, []string{"Ann", "Old"}},
		{"max results", listUsersOptions{maxResults: 1}, []string{"Ann"}, []string{"Bot", "Old"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/users/search": {body: users}})
			listUsersOpts = tt.opts
			defer func() { listUsersOpts = listUsersOptions{} }()

			out, err := captureStdout(t, func() error { return runListUsers(nil, nil) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("expected %q in output:\n%s", w, out)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(out, w) {
					t.Errorf("did not expect %q in output:\n%s", w, out)
				}
			}
			if rr.count(http.MethodGet, "/rest/api/3/users/search") != 1 {
				t.Errorf("expected a single page request")
			}
		})
	}

	t.Run("paginates full pages", func(t *testing.T) {
		var starts []string
		useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			starts = append(starts, r.URL.Query().Get("startAt"))
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("startAt") == "0" {
				page := make([]map[string]any, 100)
				for i := range page {
					page[i] = map[string]any{"accountId": fmt.Sprint(i), "displayName": fmt.Sprintf("U%d", i), "accountType": "atlassian", "active": true}
				}
				_, _ = w.Write([]byte(toJSON(t, page)))
				return
			}
			_, _ = w.Write([]byte(`[{"accountId":"x","displayName":"Last","accountType":"atlassian","active":true}]`))
		})
		listUsersOpts = listUsersOptions{format: "json"}
		defer func() { listUsersOpts = listUsersOptions{} }()

		out, err := captureStdout(t, func() error { return runListUsers(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []userOutput
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 101 || items[100].DisplayName != "Last" {
			t.Errorf("unexpected JSON (err %v), got %d items", err, len(items))
		}
		if strings.Join(starts, ",") != "0,100" {
			t.Errorf("unexpected startAt sequence %v", starts)
		}
	})

	t.Run("empty and error", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/users/search": {body: `[]`}})
		listUsersOpts = listUsersOptions{}
		out, err := captureStdout(t, func() error { return runListUsers(nil, nil) })
		if err != nil || !strings.Contains(out, "No users found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
		useRecordingRouter(t, nil)
		if err := runListUsers(nil, nil); err == nil {
			t.Error("expected error")
		}
	})
}

func TestRunListIssueTypeSchemes(t *testing.T) {
	longDesc := strings.Repeat("y", 45)
	routes := map[string]mockRoute{
		"GET /rest/api/3/issuetypescheme": {body: toJSON(t, map[string]any{
			"isLast": true,
			"values": []map[string]any{
				{"id": "2", "name": "zeta scheme", "description": longDesc},
				{"id": "1", "name": "Default Scheme", "isDefault": true},
			},
		})},
		"GET /rest/api/3/project": {body: `[{"id":"10000","key":"BBB"},{"id":"10001","key":"AAA"}]`},
		"GET /rest/api/3/issuetypescheme/project": {body: toJSON(t, map[string]any{
			"isLast": true,
			"values": []map[string]any{
				{"issueTypeScheme": map[string]any{"id": "2", "name": "zeta scheme"}, "projectIds": []string{"10000", "10001", "99999"}},
			},
		})},
	}

	t.Run("table", func(t *testing.T) {
		rr := useRecordingRouter(t, routes)
		listIssueTypeSchemesFormat = "table"

		out, err := captureStdout(t, func() error { return runListIssueTypeSchemes(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Index(out, "Default Scheme") > strings.Index(out, "zeta scheme") {
			t.Errorf("expected sorted by name:\n%s", out)
		}
		for _, want := range []string{"Yes", "AAA, BBB", strings.Repeat("y", 37) + "...", "Found 2 issue type schemes"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		req, _ := rr.find(http.MethodGet, "/rest/api/3/issuetypescheme/project")
		if !strings.Contains(req.Query, "projectId=10000") || !strings.Contains(req.Query, "projectId=10001") {
			t.Errorf("expected project ids in query %q", req.Query)
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, routes)
		listIssueTypeSchemesFormat = "json"
		defer func() { listIssueTypeSchemesFormat = "table" }()

		out, err := captureStdout(t, func() error { return runListIssueTypeSchemes(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []issueTypeSchemeInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[1].Projects != "AAA, BBB" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("mapping failure is not fatal", func(t *testing.T) {
		r := map[string]mockRoute{}
		for k, v := range routes {
			r[k] = v
		}
		delete(r, "GET /rest/api/3/issuetypescheme/project")
		useRecordingRouter(t, r)
		listIssueTypeSchemesFormat = "table"
		out, err := captureStdout(t, func() error { return runListIssueTypeSchemes(nil, nil) })
		if err != nil || strings.Contains(out, "AAA") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	t.Run("errors and empty", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issuetypescheme": {body: `{"isLast":true,"values":[]}`}})
		out, err := captureStdout(t, func() error { return runListIssueTypeSchemes(nil, nil) })
		if err != nil || !strings.Contains(out, "No issue type schemes found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useRecordingRouter(t, nil)
		if err := runListIssueTypeSchemes(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get issue type schemes") {
			t.Errorf("expected error, got %v", err)
		}

		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issuetypescheme": routes["GET /rest/api/3/issuetypescheme"]})
		if err := runListIssueTypeSchemes(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get projects") {
			t.Errorf("expected projects error, got %v", err)
		}

		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issuetypescheme": routes["GET /rest/api/3/issuetypescheme"],
			"GET /rest/api/3/project":         {body: `[{"id":"abc","key":"X"}]`},
		})
		if err := runListIssueTypeSchemes(nil, nil); err == nil || !strings.Contains(err.Error(), "invalid project ID") {
			t.Errorf("expected invalid project id error, got %v", err)
		}
	})
}

func TestRunListWorkflowSchemes(t *testing.T) {
	routes := map[string]mockRoute{
		"GET /rest/api/3/workflowscheme": {body: toJSON(t, map[string]any{
			"isLast": true,
			"values": []map[string]any{
				{"id": 2, "name": "zeta", "description": strings.Repeat("d", 35), "defaultWorkflow": strings.Repeat("w", 25)},
				{"id": 1, "name": "Alpha", "defaultWorkflow": "jira"},
			},
		})},
		"GET /rest/api/3/project": {body: `[{"id":"10000","key":"PROJ"}]`},
		"GET /rest/api/3/workflowscheme/project": {body: toJSON(t, map[string]any{
			"values": []map[string]any{
				{"workflowScheme": map[string]any{"id": 2, "name": "zeta"}, "projectIds": []string{"10000"}},
			},
		})},
	}

	t.Run("table", func(t *testing.T) {
		useRecordingRouter(t, routes)
		listWorkflowSchemesFormat = "table"

		out, err := captureStdout(t, func() error { return runListWorkflowSchemes(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Index(out, "Alpha") > strings.Index(out, "zeta") {
			t.Errorf("expected sorted output:\n%s", out)
		}
		for _, want := range []string{"PROJ", strings.Repeat("w", 17) + "...", strings.Repeat("d", 27) + "...", "Found 2 workflow schemes"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, routes)
		listWorkflowSchemesFormat = "json"
		defer func() { listWorkflowSchemesFormat = "table" }()

		out, err := captureStdout(t, func() error { return runListWorkflowSchemes(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []workflowSchemeInfo
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[1].Projects != "PROJ" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("errors and empty", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/workflowscheme": {body: `{"isLast":true,"values":[]}`}})
		out, err := captureStdout(t, func() error { return runListWorkflowSchemes(nil, nil) })
		if err != nil || !strings.Contains(out, "No workflow schemes found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useRecordingRouter(t, nil)
		if err := runListWorkflowSchemes(nil, nil); err == nil {
			t.Error("expected error")
		}

		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/workflowscheme": routes["GET /rest/api/3/workflowscheme"]})
		if err := runListWorkflowSchemes(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get projects") {
			t.Errorf("expected projects error, got %v", err)
		}

		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/workflowscheme": routes["GET /rest/api/3/workflowscheme"],
			"GET /rest/api/3/project":        {body: `[{"id":"abc","key":"X"}]`},
		})
		if err := runListWorkflowSchemes(nil, nil); err == nil || !strings.Contains(err.Error(), "invalid project ID") {
			t.Errorf("expected invalid project id error, got %v", err)
		}

		// association lookup failure is not fatal
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/workflowscheme": routes["GET /rest/api/3/workflowscheme"],
			"GET /rest/api/3/project":        routes["GET /rest/api/3/project"],
		})
		listWorkflowSchemesFormat = "table"
		if _, err := captureStdout(t, func() error { return runListWorkflowSchemes(nil, nil) }); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}
