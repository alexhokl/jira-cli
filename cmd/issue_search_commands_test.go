package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// searchPage is one page of a GET /rest/api/3/search/jql response
type searchPage struct {
	issues        []map[string]any
	nextPageToken string
}

// searchServer serves paged JQL search results keyed by nextPageToken, records
// the JQL of each search and the body of each issue edit, and fails edits of
// issues listed in failEdits.
type searchServer struct {
	mu        sync.Mutex
	pages     map[string]searchPage // keyed by incoming nextPageToken ("" for first page)
	failEdits map[string]bool
	jqls      []string
	edits     map[string]map[string]any
	extra     map[string]mockRoute
}

func (s *searchServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if route, ok := s.extra[r.Method+" "+r.URL.Path]; ok {
			if route.status != 0 {
				w.WriteHeader(route.status)
			}
			_, _ = w.Write([]byte(route.body))
			return
		}
		switch {
		case r.URL.Path == "/rest/api/3/search/jql":
			s.jqls = append(s.jqls, r.URL.Query().Get("jql"))
			page, ok := s.pages[r.URL.Query().Get("nextPageToken")]
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errorMessages":["bad token"]}`))
				return
			}
			resp := map[string]any{"issues": page.issues, "isLast": page.nextPageToken == ""}
			if page.nextPageToken != "" {
				resp["nextPageToken"] = page.nextPageToken
			}
			_, _ = w.Write([]byte(toJSON(t, resp)))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/api/3/issue/"):
			key := strings.TrimPrefix(r.URL.Path, "/rest/api/3/issue/")
			if s.failEdits[key] {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errorMessages":["nope"]}`))
				return
			}
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if s.edits == nil {
				s.edits = map[string]map[string]any{}
			}
			s.edits[key] = body
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{}`))
		}
	}
}

func useSearchServer(t *testing.T, s *searchServer) *searchServer {
	t.Helper()
	useMockServer(t, s.handler(t))
	return s
}

func searchIssue(key, summary string, fields map[string]any) map[string]any {
	f := map[string]any{"summary": summary}
	for k, v := range fields {
		f[k] = v
	}
	return map[string]any{"key": key, "id": "1", "fields": f}
}

func twoPages() map[string]searchPage {
	return map[string]searchPage{
		"":      {issues: []map[string]any{searchIssue("PROJ-1", "First", nil)}, nextPageToken: "p2"},
		"p2":    {issues: []map[string]any{searchIssue("PROJ-2", "Second", nil)}},
		"empty": {},
	}
}

func TestRunListIssues(t *testing.T) {
	fullIssue := func(key, status, priority string, assignee any) map[string]any {
		fields := map[string]any{
			"status":    map[string]any{"name": status},
			"priority":  map[string]any{"name": priority},
			"issuetype": map[string]any{"name": "Bug"},
			"reporter":  map[string]any{"displayName": "Rita"},
		}
		if assignee != nil {
			fields["assignee"] = assignee
		}
		return searchIssue(key, "Summary "+key, fields)
	}

	t.Run("text output with colours by category", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: map[string]searchPage{
			"": {issues: []map[string]any{
				fullIssue("PROJ-1", "Done", "High", map[string]any{"displayName": "Ann"}),
				fullIssue("PROJ-2", "In Progress", "Medium", nil),
				fullIssue("PROJ-3", "Blocked", "Low", nil),
				fullIssue("PROJ-4", "To Do", "Normal", nil),
				searchIssue("PROJ-5", "Bare", nil),
			}},
		}})
		listIssuesOpts = listIssuesOptions{project: "PROJ"}
		defer func() { listIssuesOpts = listIssuesOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssues(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{
			"PROJ-1 [Bug] Summary PROJ-1 (Done) - Ann <- Rita [High]",
			"PROJ-2 [Bug] Summary PROJ-2 (In Progress) - Unassigned <- Rita [Medium]",
			"PROJ-3 [Bug] Summary PROJ-3 (Blocked) - Unassigned <- Rita [Low]",
			"PROJ-4 [Bug] Summary PROJ-4 (To Do) - Unassigned <- Rita [Normal]",
			"PROJ-5 Bare - Unassigned\n",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		if len(s.jqls) != 1 || s.jqls[0] != "project = PROJ ORDER BY status DESC" {
			t.Errorf("unexpected JQL %v", s.jqls)
		}
	})

	t.Run("raw jql with prefix filters and pagination", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: twoPages()})
		listIssuesOpts = listIssuesOptions{jql: "assignee = currentUser()", project: "PROJ", statusCategories: []string{"TODO", "DONE"}, idOnly: true}
		defer func() { listIssuesOpts = listIssuesOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssues(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "PROJ-1\nPROJ-2\n" {
			t.Errorf("unexpected output %q", out)
		}
		want := `project = PROJ AND statusCategory IN ("To Do", Done) AND (assignee = currentUser())`
		if len(s.jqls) != 2 || s.jqls[0] != want {
			t.Errorf("unexpected JQL %v, want %q", s.jqls, want)
		}
	})

	t.Run("raw jql only", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: twoPages()})
		listIssuesOpts = listIssuesOptions{jql: "labels = x", maxResults: 1, idOnly: true}
		defer func() { listIssuesOpts = listIssuesOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssues(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "PROJ-1\n" || len(s.jqls) != 1 || s.jqls[0] != "labels = x" {
			t.Errorf("unexpected output %q / JQL %v", out, s.jqls)
		}
	})

	t.Run("json", func(t *testing.T) {
		useSearchServer(t, &searchServer{pages: map[string]searchPage{
			"": {issues: []map[string]any{fullIssue("PROJ-1", "Done", "High", map[string]any{"displayName": "Ann"}), {"key": "PROJ-2", "fields": map[string]any{}}}},
		}})
		listIssuesOpts = listIssuesOptions{project: "PROJ", format: "json"}
		defer func() { listIssuesOpts = listIssuesOptions{} }()

		out, err := captureStdout(t, func() error { return runListIssues(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []issueOutput
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 {
			t.Fatalf("unexpected JSON %q (err %v)", out, err)
		}
		want := issueOutput{Key: "PROJ-1", Type: "Bug", Summary: "Summary PROJ-1", Status: "Done", Assignee: "Ann", Reporter: "Rita", Priority: "High"}
		if items[0] != want || items[1] != (issueOutput{Key: "PROJ-2"}) {
			t.Errorf("unexpected items %+v", items)
		}
	})

	t.Run("no issues", func(t *testing.T) {
		useSearchServer(t, &searchServer{pages: map[string]searchPage{"": {}}})
		listIssuesOpts = listIssuesOptions{project: "PROJ"}
		defer func() { listIssuesOpts = listIssuesOptions{} }()
		out, err := captureStdout(t, func() error { return runListIssues(nil, nil) })
		if err != nil || !strings.Contains(out, "No issues found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	errorCases := []struct {
		name    string
		opts    listIssuesOptions
		wantErr string
	}{
		{"id only with json", listIssuesOptions{project: "P", idOnly: true, format: "json"}, "cannot be used together"},
		{"bad category with jql", listIssuesOptions{jql: "x = 1", statusCategories: []string{"NOPE"}}, "invalid status category"},
		{"bad custom field", listIssuesOptions{customFields: []string{"novalue"}}, "invalid custom field format"},
		{"search fails", listIssuesOptions{jql: "fail"}, "bad token"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			useSearchServer(t, &searchServer{pages: map[string]searchPage{}})
			listIssuesOpts = tt.opts
			defer func() { listIssuesOpts = listIssuesOptions{} }()
			if err := runListIssues(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestRunBulkUpdateDeleteLabel(t *testing.T) {
	t.Run("validation", func(t *testing.T) {
		bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{name: "  "}
		defer func() { bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{} }()
		if err := runBulkUpdateDeleteLabel(nil, nil); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
			t.Errorf("expected validation error, got %v", err)
		}
	})

	t.Run("dry run", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: twoPages()})
		bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{name: "old label", project: "PROJ", dryRun: true}
		defer func() { bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{} }()

		out, err := captureStdout(t, func() error { return runBulkUpdateDeleteLabel(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"Searching for issues with label 'old label' in project 'PROJ'", "Found 2 issue(s)", "DRY RUN", "  PROJ-1 First", "  PROJ-2 Second", "Total: 2 issue(s) would have label 'old label' removed"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		if s.jqls[0] != `project = PROJ AND labels = "old label"` || len(s.edits) != 0 {
			t.Errorf("unexpected JQL %v or edits %v", s.jqls, s.edits)
		}
	})

	t.Run("apply with failure", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: twoPages(), failEdits: map[string]bool{"PROJ-2": true}})
		bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{name: "old"}
		defer func() { bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{} }()

		out, err := captureStdout(t, func() error { return runBulkUpdateDeleteLabel(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "PROJ-1 First - OK") || !strings.Contains(out, "PROJ-2 Second - FAILED") || !strings.Contains(out, "Completed: 1 succeeded, 1 failed") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if formatAny(s.edits["PROJ-1"]["update"]) != "map[labels:[map[remove:old]]]" {
			t.Errorf("unexpected edit %v", s.edits["PROJ-1"])
		}
	})

	t.Run("none found and search error", func(t *testing.T) {
		useSearchServer(t, &searchServer{pages: map[string]searchPage{"": {}}})
		bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{name: "x"}
		defer func() { bulkUpdateDeleteLabelOpts = bulkUpdateDeleteLabelOptions{} }()
		out, err := captureStdout(t, func() error { return runBulkUpdateDeleteLabel(nil, nil) })
		if err != nil || !strings.Contains(out, "No issues found with label 'x'") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useSearchServer(t, &searchServer{})
		_, err = captureStdout(t, func() error { return runBulkUpdateDeleteLabel(nil, nil) })
		if err == nil || !strings.Contains(err.Error(), "failed to search issues") {
			t.Errorf("expected search error, got %v", err)
		}
	})
}

func TestRunBulkUpdateRenameLabel(t *testing.T) {
	validation := []struct {
		opts    bulkUpdateRenameLabelOptions
		wantErr string
	}{
		{bulkUpdateRenameLabelOptions{newLabel: "b"}, "old label cannot be empty"},
		{bulkUpdateRenameLabelOptions{oldLabel: "a"}, "new label cannot be empty"},
		{bulkUpdateRenameLabelOptions{oldLabel: "a", newLabel: " a "}, "are the same"},
	}
	for _, tt := range validation {
		bulkUpdateRenameLabelOpts = tt.opts
		if err := runBulkUpdateRenameLabel(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("%+v: expected %q, got %v", tt.opts, tt.wantErr, err)
		}
	}
	defer func() { bulkUpdateRenameLabelOpts = bulkUpdateRenameLabelOptions{} }()

	t.Run("dry run", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: twoPages()})
		bulkUpdateRenameLabelOpts = bulkUpdateRenameLabelOptions{oldLabel: "a", newLabel: "b", project: "PROJ", dryRun: true}

		out, err := captureStdout(t, func() error { return runBulkUpdateRenameLabel(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "in project 'PROJ'") || !strings.Contains(out, "Total: 2 issue(s) would have label 'a' replaced with 'b'") || len(s.edits) != 0 {
			t.Errorf("unexpected output:\n%s", out)
		}
	})

	t.Run("apply", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: twoPages(), failEdits: map[string]bool{"PROJ-1": true}})
		bulkUpdateRenameLabelOpts = bulkUpdateRenameLabelOptions{oldLabel: "a", newLabel: "b"}

		out, err := captureStdout(t, func() error { return runBulkUpdateRenameLabel(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Completed: 1 succeeded, 1 failed") || !strings.Contains(out, "Label 'a' has been renamed to 'b'") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if formatAny(s.edits["PROJ-2"]["update"]) != "map[labels:[map[remove:a] map[add:b]]]" {
			t.Errorf("unexpected edit %v", s.edits["PROJ-2"])
		}
	})

	t.Run("none found and search error", func(t *testing.T) {
		useSearchServer(t, &searchServer{pages: map[string]searchPage{"": {}}})
		bulkUpdateRenameLabelOpts = bulkUpdateRenameLabelOptions{oldLabel: "a", newLabel: "b"}
		out, err := captureStdout(t, func() error { return runBulkUpdateRenameLabel(nil, nil) })
		if err != nil || !strings.Contains(out, "No issues found with label 'a'") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}

		useSearchServer(t, &searchServer{})
		_, err = captureStdout(t, func() error { return runBulkUpdateRenameLabel(nil, nil) })
		if err == nil || !strings.Contains(err.Error(), "failed to search issues") {
			t.Errorf("expected search error, got %v", err)
		}
	})
}

func TestRunBulkUpdateCustomFieldValue(t *testing.T) {
	extra := func(t *testing.T) map[string]mockRoute {
		return map[string]mockRoute{
			"GET /rest/api/3/field":                               {body: customFieldsJSON(t)},
			"GET /rest/api/3/issuetype":                           {body: `[{"id":"10","name":"Task"}]`},
			"GET /rest/api/3/issue/createmeta/PROJ/issuetypes/10": {body: createMetaJSON(t)},
		}
	}
	pages := func() map[string]searchPage {
		return map[string]searchPage{
			"": {issues: []map[string]any{
				searchIssue("PROJ-1", "First", map[string]any{"issuetype": map[string]any{"name": "Task"}}),
				searchIssue("PROJ-2", "Second", nil),
			}},
		}
	}
	defer func() { bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{} }()

	t.Run("validation", func(t *testing.T) {
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: " "}
		if err := runBulkUpdateCustomFieldValue(nil, nil); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
			t.Errorf("expected empty name error, got %v", err)
		}
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: "Team", oldVal: "a", newVal: "a"}
		if err := runBulkUpdateCustomFieldValue(nil, nil); err == nil || !strings.Contains(err.Error(), "are the same") {
			t.Errorf("expected same value error, got %v", err)
		}
	})

	t.Run("apply option field", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: pages(), extra: extra(t)})
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: "Team", oldVal: "Alpha", newVal: "Beta", project: "PROJ"}

		out, err := captureStdout(t, func() error { return runBulkUpdateCustomFieldValue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Completed: 2 succeeded, 0 failed") || !strings.Contains(out, "in project 'PROJ'") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if s.jqls[0] != "project = PROJ AND Team = Alpha" {
			t.Errorf("unexpected JQL %q", s.jqls[0])
		}
		if formatAny(s.edits["PROJ-1"]["fields"]) != "map[customfield_10001:map[id:501]]" {
			t.Errorf("expected option id from allowed values, got %v", s.edits["PROJ-1"])
		}
		// PROJ-2 has no issue type, so no allowed values are looked up for it
		// and those of PROJ-1 must not be reused
		if formatAny(s.edits["PROJ-2"]["fields"]) != "map[customfield_10001:map[value:Beta]]" {
			t.Errorf("expected option value for second issue, got %v", s.edits["PROJ-2"])
		}
	})

	t.Run("allowed values are not reused across projects", func(t *testing.T) {
		// createmeta of OTHER is not routed, so its lookup fails
		s := useSearchServer(t, &searchServer{
			pages: map[string]searchPage{
				"": {issues: []map[string]any{
					searchIssue("PROJ-1", "First", map[string]any{"issuetype": map[string]any{"name": "Task"}}),
					searchIssue("OTHER-1", "Other", map[string]any{"issuetype": map[string]any{"name": "Task"}}),
				}},
			},
			extra: extra(t),
		})
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: "Team", oldVal: "Alpha", newVal: "Beta"}

		out, err := captureStdout(t, func() error { return runBulkUpdateCustomFieldValue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Completed: 2 succeeded, 0 failed") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if formatAny(s.edits["PROJ-1"]["fields"]) != "map[customfield_10001:map[id:501]]" {
			t.Errorf("expected option id for PROJ-1, got %v", s.edits["PROJ-1"])
		}
		if formatAny(s.edits["OTHER-1"]["fields"]) != "map[customfield_10001:map[value:Beta]]" {
			t.Errorf("expected option value for OTHER-1, got %v", s.edits["OTHER-1"])
		}
	})

	t.Run("conversion and edit failures", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: pages(), extra: extra(t), failEdits: map[string]bool{"PROJ-2": true}})
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: "Story Points", oldVal: "1", newVal: "two"}

		out, err := captureStdout(t, func() error { return runBulkUpdateCustomFieldValue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Completed: 0 succeeded, 2 failed") {
			t.Errorf("unexpected output:\n%s", out)
		}
		if s.jqls[0] != `"Story Points" = 1` {
			t.Errorf("unexpected JQL %q", s.jqls[0])
		}
	})

	t.Run("cf notation passes value through", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: pages(), extra: extra(t)})
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: "cf[10009]", oldVal: "x", newVal: "y"}

		if _, err := captureStdout(t, func() error { return runBulkUpdateCustomFieldValue(nil, nil) }); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if formatAny(s.edits["PROJ-2"]["fields"]) != "map[cf[10009]:y]" {
			t.Errorf("unexpected edit %v", s.edits["PROJ-2"])
		}
	})

	t.Run("dry run", func(t *testing.T) {
		s := useSearchServer(t, &searchServer{pages: pages(), extra: extra(t)})
		bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: "Team", oldVal: "Alpha", newVal: "Beta", dryRun: true}

		out, err := captureStdout(t, func() error { return runBulkUpdateCustomFieldValue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Total: 2 issue(s) would have 'Team' changed from 'Alpha' to 'Beta'") || len(s.edits) != 0 {
			t.Errorf("unexpected output:\n%s", out)
		}
	})

	errorCases := []struct {
		name    string
		field   string
		server  *searchServer
		wantErr string
		wantOut string
	}{
		{"field metadata fails", "Team", &searchServer{}, "failed to get custom field information", ""},
		{"unknown field", "Nope", &searchServer{}, `custom field "Nope" not found`, ""},
		{"search fails", "Team", &searchServer{pages: map[string]searchPage{}}, "failed to search issues", ""},
		{"none found", "Team", &searchServer{pages: map[string]searchPage{"": {}}}, "", "No issues found with 'Team' = 'Alpha'"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name != "field metadata fails" {
				tt.server.extra = extra(t)
			}
			useSearchServer(t, tt.server)
			bulkUpdateCustomFieldValueOpts = bulkUpdateCustomFieldValueOptions{name: tt.field, oldVal: "Alpha", newVal: "Beta"}
			out, err := captureStdout(t, func() error { return runBulkUpdateCustomFieldValue(nil, nil) })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("expected %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil || !strings.Contains(out, tt.wantOut) {
				t.Errorf("expected %q, got %q (err %v)", tt.wantOut, out, err)
			}
		})
	}
}
