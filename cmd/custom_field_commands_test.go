package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// allFieldsJSON is a GET /rest/api/3/field response with two custom fields
const allFieldsJSON = `[
	{"id":"summary","name":"Summary","custom":false},
	{"id":"customfield_1","name":"Team","custom":true,"schema":{"type":"option","custom":"com.atlassian.jira.plugin.system.customfieldtypes:select"}},
	{"id":"customfield_2","name":"labels extra","custom":true,"schema":{"type":"array","items":"string","custom":"plain"}},
	{"id":"customfield_3","name":"No Schema","custom":true}
]`

func TestRunListCustomFields_All(t *testing.T) {
	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/field": {body: allFieldsJSON}})
	listCustomFieldsOpts = listCustomFieldsOptions{}

	out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"ID", "customfield_1  Team", "option", "select", "string[]", "plain", "unknown", "Found 3 custom fields"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Summary") {
		t.Errorf("expected system fields excluded:\n%s", out)
	}
	if strings.Index(out, "labels extra") > strings.Index(out, "Team") {
		t.Errorf("expected case-insensitive sort:\n%s", out)
	}
}

func TestRunListCustomFields_ShowContexts(t *testing.T) {
	useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/3/field":
			_, _ = w.Write([]byte(allFieldsJSON))
		case "/rest/api/3/field/customfield_1/context/issuetypemapping":
			_, _ = w.Write([]byte(`{"isLast":true,"values":[{"contextId":"1","issueTypeId":"10"},{"contextId":"1","issueTypeId":"10"},{"contextId":"2","issueTypeId":"99"}]}`))
		case "/rest/api/3/field/customfield_2/context/issuetypemapping":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{}`))
		case "/rest/api/3/field/customfield_3/context/issuetypemapping":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{}`))
		case "/rest/api/3/issuetype":
			_, _ = w.Write([]byte(`[{"id":"10","name":"Bug"}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	listCustomFieldsOpts = listCustomFieldsOptions{showContexts: true, format: "json"}
	defer func() { listCustomFieldsOpts = listCustomFieldsOptions{} }()

	out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var items []customFieldDetails
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	got := map[string]string{}
	for _, item := range items {
		got[item.ID] = item.IssueTypes
	}
	if got["customfield_1"] != "Bug, 99" || got["customfield_2"] != "(requires admin)" || got["customfield_3"] != "(error)" {
		t.Errorf("unexpected issue types %v", got)
	}

	// table output with contexts column and a limit
	listCustomFieldsOpts = listCustomFieldsOptions{showContexts: true, maxResults: 1}
	out, err = captureStdout(t, func() error { return runListCustomFields(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "ISSUE TYPES") || !strings.Contains(out, "Found 1 custom fields") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestRunListCustomFields_Paginated(t *testing.T) {
	var queries []string
	useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/3/project/PROJ":
			_, _ = w.Write([]byte(`{"id":"10000","key":"PROJ"}`))
		case "/rest/api/3/field/search":
			queries = append(queries, r.URL.RawQuery)
			if r.URL.Query().Get("startAt") == "0" {
				_, _ = w.Write([]byte(`{"isLast":false,"values":[{"id":"customfield_1","name":"Team","schema":{"type":"option","custom":"x:select"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"isLast":true,"values":[{"id":"customfield_2","name":"Tags","schema":{"type":"array","items":"string"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	listCustomFieldsOpts = listCustomFieldsOptions{project: "PROJ", query: "t", format: "json"}
	defer func() { listCustomFieldsOpts = listCustomFieldsOptions{} }()

	out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var items []customFieldDetails
	if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 {
		t.Fatalf("unexpected JSON %q (err %v)", out, err)
	}
	if items[1].Schema != "select" || items[0].FieldType != "string[]" {
		t.Errorf("unexpected items %+v", items)
	}
	if len(queries) != 2 || !strings.Contains(queries[0], "projectIds=10000") || !strings.Contains(queries[0], "query=t") || !strings.Contains(queries[0], "type=custom") {
		t.Errorf("unexpected queries %v", queries)
	}

	t.Run("errors", func(t *testing.T) {
		useRecordingRouter(t, nil)
		listCustomFieldsOpts = listCustomFieldsOptions{project: "PROJ"}
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get project") {
			t.Errorf("expected project error, got %v", err)
		}
		listCustomFieldsOpts = listCustomFieldsOptions{query: "x"}
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get fields") {
			t.Errorf("expected fields error, got %v", err)
		}
		listCustomFieldsOpts = listCustomFieldsOptions{}
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get fields") {
			t.Errorf("expected fields error, got %v", err)
		}

		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/project/PROJ": {body: `{"id":"x"}`}})
		listCustomFieldsOpts = listCustomFieldsOptions{project: "PROJ"}
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to parse project ID") {
			t.Errorf("expected parse error, got %v", err)
		}
	})
}

func TestRunListCustomFields_ProjectAndIssueType(t *testing.T) {
	routes := map[string]mockRoute{
		"GET /rest/api/3/project/PROJ":      {body: `{"id":"10000","key":"PROJ"}`},
		"GET /rest/api/3/issuetype/project": {body: `[{"id":"5","name":"Story"},{"id":"6","name":"Bug"}]`},
		"GET /rest/api/3/field":             {body: allFieldsJSON},
		"GET /rest/api/3/projects/fields": {body: `{"isLast":true,"values":[
			{"fieldId":"summary"},{"fieldId":"customfield_1"},{"fieldId":"customfield_2"},{"fieldId":"customfield_77"}
		]}`},
	}

	rr := useRecordingRouter(t, routes)
	listCustomFieldsOpts = listCustomFieldsOptions{project: "PROJ", issueType: "bug", format: "json"}
	defer func() { listCustomFieldsOpts = listCustomFieldsOptions{} }()

	out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var items []customFieldDetails
	if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 3 {
		t.Fatalf("unexpected JSON %q (err %v)", out, err)
	}
	if items[0].ID != "customfield_77" || items[0].FieldType != "unknown" {
		t.Errorf("expected unknown field to use its ID as name, got %+v", items[0])
	}
	req, _ := rr.find(http.MethodGet, "/rest/api/3/projects/fields")
	if !strings.Contains(req.Query, "projectId=10000") || !strings.Contains(req.Query, "workTypeId=6") {
		t.Errorf("unexpected query %q", req.Query)
	}

	t.Run("query filter", func(t *testing.T) {
		useRecordingRouter(t, routes)
		listCustomFieldsOpts = listCustomFieldsOptions{project: "PROJ", issueType: "Bug", query: "TEAM", format: "json"}
		out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []customFieldDetails
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 1 || items[0].Name != "Team" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	errorCases := []struct {
		name    string
		drop    string
		replace map[string]mockRoute
		wantErr string
	}{
		{name: "project", drop: "GET /rest/api/3/project/PROJ", wantErr: "failed to get project"},
		{name: "issue types", drop: "GET /rest/api/3/issuetype/project", wantErr: "failed to get issue types"},
		{name: "fields", drop: "GET /rest/api/3/field", wantErr: "failed to get fields"},
		{name: "project fields", drop: "GET /rest/api/3/projects/fields", wantErr: "failed to get project fields"},
		{name: "unknown issue type", replace: map[string]mockRoute{"GET /rest/api/3/issuetype/project": {body: `[{"id":"5","name":"Story"}]`}}, wantErr: `issue type "bug" not found in project PROJ`},
		{name: "bad issue type id", replace: map[string]mockRoute{"GET /rest/api/3/issuetype/project": {body: `[{"id":"x","name":"Bug"}]`}}, wantErr: "failed to parse issue type ID"},
		{name: "bad project id", replace: map[string]mockRoute{"GET /rest/api/3/project/PROJ": {body: `{"id":"x"}`}}, wantErr: "failed to parse project ID"},
	}
	for _, tt := range errorCases {
		t.Run("error "+tt.name, func(t *testing.T) {
			r := map[string]mockRoute{}
			for k, v := range routes {
				r[k] = v
			}
			delete(r, tt.drop)
			for k, v := range tt.replace {
				r[k] = v
			}
			useRecordingRouter(t, r)
			listCustomFieldsOpts = listCustomFieldsOptions{project: "PROJ", issueType: "bug"}
			if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestRunListCustomFields_IssueTypeOnly(t *testing.T) {
	handler := func(mappingStatus map[string]int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/rest/api/3/issuetype":
				_, _ = w.Write([]byte(`[{"id":"10","name":"Bug"}]`))
			case "/rest/api/3/field":
				_, _ = w.Write([]byte(allFieldsJSON))
			case "/rest/api/3/field/customfield_1/context/issuetypemapping":
				if s := mappingStatus["customfield_1"]; s != 0 {
					w.WriteHeader(s)
					_, _ = w.Write([]byte(`{}`))
					return
				}
				_, _ = w.Write([]byte(`{"values":[{"contextId":"1","issueTypeId":"10"}]}`))
			case "/rest/api/3/field/customfield_2/context/issuetypemapping":
				_, _ = w.Write([]byte(`{"values":[{"contextId":"1","issueTypeId":"11"}]}`))
			case "/rest/api/3/field/customfield_3/context/issuetypemapping":
				if s := mappingStatus["customfield_3"]; s != 0 {
					w.WriteHeader(s)
					_, _ = w.Write([]byte(`{}`))
					return
				}
				_, _ = w.Write([]byte(`{"values":[]}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}

	useMockServer(t, handler(nil))
	listCustomFieldsOpts = listCustomFieldsOptions{issueType: "bug", format: "json"}
	defer func() { listCustomFieldsOpts = listCustomFieldsOptions{} }()

	out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var items []customFieldDetails
	if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 {
		t.Fatalf("unexpected JSON %q (err %v)", out, err)
	}
	if items[0].ID != "customfield_3" || items[1].ID != "customfield_1" {
		t.Errorf("unexpected items %+v", items)
	}

	t.Run("query filter and skipped errors", func(t *testing.T) {
		useMockServer(t, handler(map[string]int{"customfield_3": http.StatusInternalServerError}))
		listCustomFieldsOpts = listCustomFieldsOptions{issueType: "Bug", query: "schema"}
		out, err := captureStdout(t, func() error { return runListCustomFields(nil, nil) })
		if err != nil || !strings.Contains(out, "No custom fields found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	t.Run("permission error", func(t *testing.T) {
		useMockServer(t, handler(map[string]int{"customfield_1": http.StatusForbidden}))
		listCustomFieldsOpts = listCustomFieldsOptions{issueType: "Bug"}
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "requires Jira administrator permissions") {
			t.Errorf("expected permission error, got %v", err)
		}
	})

	t.Run("unknown issue type and errors", func(t *testing.T) {
		useMockServer(t, handler(nil))
		listCustomFieldsOpts = listCustomFieldsOptions{issueType: "Epic"}
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), `issue type "Epic" not found`) {
			t.Errorf("expected not found error, got %v", err)
		}

		useRecordingRouter(t, nil)
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get issue types") {
			t.Errorf("expected issue types error, got %v", err)
		}

		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/issuetype": {body: `[{"id":"10","name":"Epic"}]`}})
		if err := runListCustomFields(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to get fields") {
			t.Errorf("expected fields error, got %v", err)
		}
	})
}

func TestGetIssueTypesForField(t *testing.T) {
	tests := []struct {
		name    string
		routes  map[string]mockRoute
		want    string
		wantErr string
	}{
		{"no mappings", map[string]mockRoute{"GET /rest/api/3/field/f/context/issuetypemapping": {body: `{"values":[]}`}}, "All issue types", ""},
		{"any issue type", map[string]mockRoute{"GET /rest/api/3/field/f/context/issuetypemapping": {body: `{"values":[{"contextId":"1","isAnyIssueType":true}]}`}}, "All issue types", ""},
		{"only empty ids", map[string]mockRoute{
			"GET /rest/api/3/field/f/context/issuetypemapping": {body: `{"values":[{"contextId":"1"}]}`},
			"GET /rest/api/3/issuetype":                        {body: `[]`},
		}, "None", ""},
		{"issue types fail", map[string]mockRoute{"GET /rest/api/3/field/f/context/issuetypemapping": {body: `{"values":[{"contextId":"1","issueTypeId":"1"}]}`}}, "", "failed to get issue types"},
		{"mapping fails", nil, "", "404"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useRecordingRouter(t, tt.routes)
			got, err := getIssueTypesForField(newClient(), getAuthContext(), "f")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("expected %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("got %q (err %v), want %q", got, err, tt.want)
			}
		})
	}
}

func TestFieldAppliesToIssueType(t *testing.T) {
	tests := []struct {
		body string
		want bool
	}{
		{`{"values":[{"contextId":"1","isAnyIssueType":true}]}`, true},
		{`{"values":[{"contextId":"1","issueTypeId":"10"}]}`, true},
		{`{"values":[{"contextId":"1","issueTypeId":"11"}]}`, false},
	}
	for _, tt := range tests {
		useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/field/f/context/issuetypemapping": {body: tt.body}})
		got, err := fieldAppliesToIssueType(newClient(), getAuthContext(), "f", "10")
		if err != nil || got != tt.want {
			t.Errorf("%s: got %v (err %v), want %v", tt.body, got, err, tt.want)
		}
	}
}

// customFieldValueRoutes serves a field with two contexts and options
func customFieldValueRoutes() map[string]mockRoute {
	return map[string]mockRoute{
		"GET /rest/api/3/field": {body: allFieldsJSON},
		"GET /rest/api/3/field/customfield_1/context": {body: `{"isLast":true,"values":[
			{"id":"100","name":"Global","description":"","isAnyIssueType":true,"isGlobalContext":true},
			{"id":"200","name":"Project ctx","description":"","isAnyIssueType":true,"isGlobalContext":false},
			{"id":"300","name":"Other ctx","description":"","isAnyIssueType":true,"isGlobalContext":false},
			{"id":"bad","name":"Bad","description":"","isAnyIssueType":true,"isGlobalContext":false}
		]}`},
		"GET /rest/api/3/project/PROJ": {body: `{"id":"10000","key":"PROJ"}`},
		"GET /rest/api/3/field/customfield_1/context/projectmapping": {body: `{"isLast":true,"values":[
			{"contextId":"200","projectId":"10000"},{"contextId":"300","projectId":"20000"}
		]}`},
		"GET /rest/api/3/field/customfield_1/context/100/option": {body: `{"isLast":true,"values":[
			{"id":"1","value":"Alpha","disabled":false},{"id":"2","value":"Old","disabled":true}
		]}`},
		"GET /rest/api/3/field/customfield_1/context/200/option": {body: `{"isLast":true,"values":[{"id":"3","value":"Gamma","disabled":false}]}`},
		"GET /rest/api/3/field/customfield_1/context/300/option": {body: `{"isLast":true,"values":[]}`},
	}
}

func TestRunListCustomFieldValues(t *testing.T) {
	tests := []struct {
		name    string
		opts    listCustomFieldValuesOptions
		want    []string
		notWant []string
	}{
		{"table", listCustomFieldValuesOptions{name: "team"}, []string{"ID", "Alpha", "Global", "Gamma", "Project ctx", "Found 2 values"}, []string{"Old", "STATUS"}},
		{"show disabled", listCustomFieldValuesOptions{name: "Team", showDisabled: true}, []string{"STATUS", "Old", "Disabled", "Active", "Found 3 values"}, nil},
		{"project filter", listCustomFieldValuesOptions{name: "Team", project: "PROJ"}, []string{"Alpha", "Gamma"}, nil},
		{"id only", listCustomFieldValuesOptions{name: "Team", idOnly: true}, []string{"1\n3\n"}, []string{"Alpha"}},
		{"value only", listCustomFieldValuesOptions{name: "Team", valueOnly: true}, []string{"Alpha\nGamma\n"}, []string{"Global"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useRecordingRouter(t, customFieldValueRoutes())
			listCustomFieldValuesOpts = tt.opts
			defer func() { listCustomFieldValuesOpts = listCustomFieldValuesOptions{} }()

			out, err := captureStdout(t, func() error { return runListCustomFieldValues(nil, nil) })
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
		})
	}

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, customFieldValueRoutes())
		listCustomFieldValuesOpts = listCustomFieldValuesOptions{name: "Team", format: "json"}
		defer func() { listCustomFieldValuesOpts = listCustomFieldValuesOptions{} }()

		out, err := captureStdout(t, func() error { return runListCustomFieldValues(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []customFieldOptionValue
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[1].ContextName != "Project ctx" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("project mapping failure keeps global contexts", func(t *testing.T) {
		routes := customFieldValueRoutes()
		delete(routes, "GET /rest/api/3/field/customfield_1/context/projectmapping")
		useRecordingRouter(t, routes)
		listCustomFieldValuesOpts = listCustomFieldValuesOptions{name: "Team", project: "PROJ", valueOnly: true}
		defer func() { listCustomFieldValuesOpts = listCustomFieldValuesOptions{} }()

		out, err := captureStdout(t, func() error { return runListCustomFieldValues(nil, nil) })
		if err != nil || out != "Alpha\n" {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	messages := []struct {
		name   string
		routes func(map[string]mockRoute)
		opts   listCustomFieldValuesOptions
		want   string
	}{
		{"no contexts", func(r map[string]mockRoute) {
			r["GET /rest/api/3/field/customfield_1/context"] = mockRoute{body: `{"isLast":true,"values":[]}`}
		}, listCustomFieldValuesOptions{name: "Team"}, "No contexts found"},
		{"no values", func(r map[string]mockRoute) {
			r["GET /rest/api/3/field/customfield_1/context/100/option"] = mockRoute{body: `{"isLast":true,"values":[]}`}
			delete(r, "GET /rest/api/3/field/customfield_1/context/200/option")
		}, listCustomFieldValuesOptions{name: "Team"}, "No values found"},
		{"only disabled", func(r map[string]mockRoute) {
			r["GET /rest/api/3/field/customfield_1/context/100/option"] = mockRoute{body: `{"isLast":true,"values":[{"id":"2","value":"Old","disabled":true}]}`}
			delete(r, "GET /rest/api/3/field/customfield_1/context/200/option")
		}, listCustomFieldValuesOptions{name: "Team"}, "No enabled values found"},
	}
	for _, tt := range messages {
		t.Run(tt.name, func(t *testing.T) {
			routes := customFieldValueRoutes()
			tt.routes(routes)
			useRecordingRouter(t, routes)
			listCustomFieldValuesOpts = tt.opts
			defer func() { listCustomFieldValuesOpts = listCustomFieldValuesOptions{} }()
			out, err := captureStdout(t, func() error { return runListCustomFieldValues(nil, nil) })
			if err != nil || !strings.Contains(out, tt.want) {
				t.Errorf("expected %q, got %q (err %v)", tt.want, out, err)
			}
		})
	}

	errorsCases := []struct {
		name    string
		routes  func(map[string]mockRoute)
		opts    listCustomFieldValuesOptions
		wantErr string
	}{
		{"fields fail", func(r map[string]mockRoute) { delete(r, "GET /rest/api/3/field") }, listCustomFieldValuesOptions{name: "Team"}, "failed to get fields"},
		{"unknown field", nil, listCustomFieldValuesOptions{name: "Nope"}, `custom field "Nope" not found`},
		{"contexts forbidden", func(r map[string]mockRoute) {
			r["GET /rest/api/3/field/customfield_1/context"] = mockRoute{status: http.StatusForbidden, body: `{}`}
		}, listCustomFieldValuesOptions{name: "Team"}, "permission denied"},
		{"contexts fail", func(r map[string]mockRoute) { delete(r, "GET /rest/api/3/field/customfield_1/context") }, listCustomFieldValuesOptions{name: "Team"}, "failed to get contexts"},
		{"project fails", func(r map[string]mockRoute) { delete(r, "GET /rest/api/3/project/PROJ") }, listCustomFieldValuesOptions{name: "Team", project: "PROJ"}, "failed to get project"},
		{"bad project id", func(r map[string]mockRoute) {
			r["GET /rest/api/3/project/PROJ"] = mockRoute{body: `{"id":"x"}`}
		}, listCustomFieldValuesOptions{name: "Team", project: "PROJ"}, "failed to parse project ID"},
	}
	for _, tt := range errorsCases {
		t.Run(tt.name, func(t *testing.T) {
			routes := customFieldValueRoutes()
			if tt.routes != nil {
				tt.routes(routes)
			}
			useRecordingRouter(t, routes)
			listCustomFieldValuesOpts = tt.opts
			defer func() { listCustomFieldValuesOpts = listCustomFieldValuesOptions{} }()
			if err := runListCustomFieldValues(nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestPaginatedContextAndOptionLookups(t *testing.T) {
	useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		first := r.URL.Query().Get("startAt") == "0"
		switch r.URL.Path {
		case "/rest/api/3/field/f/context":
			if first {
				_, _ = w.Write([]byte(`{"isLast":false,"values":[{"id":"1","name":"a","description":"","isAnyIssueType":true,"isGlobalContext":true}]}`))
			} else {
				_, _ = w.Write([]byte(`{"isLast":true,"values":[{"id":"2","name":"b","description":"","isAnyIssueType":true,"isGlobalContext":false}]}`))
			}
		case "/rest/api/3/field/f/context/projectmapping":
			if first {
				_, _ = w.Write([]byte(`{"isLast":false,"values":[{"contextId":"1","isGlobalContext":true}]}`))
			} else {
				_, _ = w.Write([]byte(`{"isLast":true,"values":[{"contextId":"2","projectId":"7"},{"contextId":"3","projectId":"8"}]}`))
			}
		case "/rest/api/3/field/f/context/1/option":
			if r.URL.Query().Get("onlyOptions") != "true" {
				t.Errorf("expected onlyOptions=true, got %q", r.URL.RawQuery)
			}
			if first {
				_, _ = w.Write([]byte(`{"isLast":false,"values":[{"id":"1","value":"x","disabled":false}]}`))
			} else {
				_, _ = w.Write([]byte(`{"isLast":true,"values":[{"id":"2","value":"y","disabled":false}]}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	client, ctx := newClient(), getAuthContext()

	contexts, err := getFieldContexts(client, ctx, "f", "")
	if err != nil || len(contexts) != 2 {
		t.Errorf("expected 2 contexts, got %d (err %v)", len(contexts), err)
	}
	mappings, err := getProjectContextMappings(client, ctx, "f", 7)
	if err != nil || len(mappings) != 2 {
		t.Errorf("expected 2 mappings (global + project), got %d (err %v)", len(mappings), err)
	}
	options, err := getOptionsForContext(client, ctx, "f", 1)
	if err != nil || len(options) != 2 {
		t.Errorf("expected 2 options, got %d (err %v)", len(options), err)
	}
	if _, err := getOptionsForContext(client, ctx, "f", 9); err == nil {
		t.Error("expected error for unknown context")
	}
}

func TestRunUpdateCustomFieldValue(t *testing.T) {
	setFlag := func(t *testing.T, value string) {
		t.Helper()
		if err := updateCustomFieldValueCmd.Flags().Set("enable", value); err != nil {
			t.Fatalf("set enable: %v", err)
		}
		t.Cleanup(func() {
			_ = updateCustomFieldValueCmd.Flags().Set("enable", "false")
			updateCustomFieldValueCmd.Flags().Lookup("enable").Changed = false
		})
	}
	defer func() { updateCustomFieldValueOpts = updateCustomFieldValueOptions{} }()

	t.Run("requires new or enable", func(t *testing.T) {
		updateCustomFieldValueOpts = updateCustomFieldValueOptions{fieldName: "Team", oldValue: "Alpha"}
		if err := runUpdateCustomFieldValue(updateCustomFieldValueCmd, nil); err == nil || !strings.Contains(err.Error(), "at least one of --new or --enable") {
			t.Errorf("expected validation error, got %v", err)
		}
	})

	t.Run("rename and disable", func(t *testing.T) {
		routes := customFieldValueRoutes()
		routes["PUT /rest/api/3/field/customfield_1/context/100/option"] = mockRoute{body: `{"options":[]}`}
		rr := useRecordingRouter(t, routes)
		setFlag(t, "false")
		updateCustomFieldValueOpts = updateCustomFieldValueOptions{fieldName: "Team", oldValue: "alpha", newValue: "Alpha 2", enable: false}

		out, err := captureStdout(t, func() error { return runUpdateCustomFieldValue(updateCustomFieldValueCmd, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, `Updated option in custom field "Team" (context: Global): renamed "alpha" -> "Alpha 2", disabled`) {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPut, "/rest/api/3/field/customfield_1/context/100/option")
		if formatAny(req.jsonBody(t)["options"]) != "[map[disabled:true id:1 value:Alpha 2]]" {
			t.Errorf("unexpected body %s", req.Body)
		}
	})

	t.Run("enable only", func(t *testing.T) {
		routes := customFieldValueRoutes()
		routes["PUT /rest/api/3/field/customfield_1/context/100/option"] = mockRoute{body: `{"options":[]}`}
		useRecordingRouter(t, routes)
		setFlag(t, "true")
		updateCustomFieldValueOpts = updateCustomFieldValueOptions{fieldName: "Team", oldValue: "Old", enable: true}

		out, err := captureStdout(t, func() error { return runUpdateCustomFieldValue(updateCustomFieldValueCmd, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "): enabled") {
			t.Errorf("unexpected output %q", out)
		}
	})

	errorCases := []struct {
		name    string
		routes  func(map[string]mockRoute)
		oldVal  string
		wantErr string
	}{
		{"unknown field", func(r map[string]mockRoute) { r["GET /rest/api/3/field"] = mockRoute{body: `[]`} }, "Alpha", "not found"},
		{"contexts fail", func(r map[string]mockRoute) { delete(r, "GET /rest/api/3/field/customfield_1/context") }, "Alpha", "failed to get contexts"},
		{"no contexts", func(r map[string]mockRoute) {
			r["GET /rest/api/3/field/customfield_1/context"] = mockRoute{body: `{"isLast":true,"values":[]}`}
		}, "Alpha", "no contexts found"},
		{"option missing", nil, "Zeta", `option "Zeta" not found in any context`},
		{"forbidden", func(r map[string]mockRoute) {
			r["PUT /rest/api/3/field/customfield_1/context/100/option"] = mockRoute{status: http.StatusForbidden, body: `{}`}
		}, "Alpha", "permission denied"},
		{"update fails", func(r map[string]mockRoute) {
			r["PUT /rest/api/3/field/customfield_1/context/100/option"] = mockRoute{status: http.StatusBadRequest, body: `{"errorMessages":["dup"]}`}
		}, "Alpha", "dup"},
		{"options lookup fails", func(r map[string]mockRoute) {
			delete(r, "GET /rest/api/3/field/customfield_1/context/100/option")
			delete(r, "GET /rest/api/3/field/customfield_1/context/200/option")
			delete(r, "GET /rest/api/3/field/customfield_1/context/300/option")
		}, "Alpha", "404"},
	}
	t.Run("reports the error of every failed context", func(t *testing.T) {
		routes := customFieldValueRoutes()
		delete(routes, "GET /rest/api/3/field/customfield_1/context/100/option")
		delete(routes, "GET /rest/api/3/field/customfield_1/context/200/option")
		useRecordingRouter(t, routes)
		updateCustomFieldValueOpts = updateCustomFieldValueOptions{fieldName: "Team", oldValue: "Alpha", newValue: "New"}

		_, err := captureStdout(t, func() error { return runUpdateCustomFieldValue(updateCustomFieldValueCmd, nil) })
		if err == nil {
			t.Fatal("expected an error")
		}
		for _, want := range []string{`context "Global"`, `context "Project ctx"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("expected %s in error, got %v", want, err)
			}
		}
	})

	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			routes := customFieldValueRoutes()
			if tt.routes != nil {
				tt.routes(routes)
			}
			useRecordingRouter(t, routes)
			updateCustomFieldValueOpts = updateCustomFieldValueOptions{fieldName: "Team", oldValue: tt.oldVal, newValue: "New"}
			_, err := captureStdout(t, func() error { return runUpdateCustomFieldValue(updateCustomFieldValueCmd, nil) })
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}
