package cmd

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fullIssueJSON is an issue response with every section runGetIssue prints
func fullIssueJSON(t *testing.T) string {
	return toJSON(t, map[string]any{
		"key": "PROJ-1",
		"id":  "10001",
		"fields": map[string]any{
			"summary": "Fix the bug",
			"status":  map[string]any{"name": "In Progress"},
			"description": map[string]any{
				"type": "doc", "version": 1,
				"content": []any{
					map[string]any{"type": "paragraph", "content": []any{
						map[string]any{"type": "text", "text": "bold", "marks": []any{map[string]any{"type": "strong"}}},
						map[string]any{"type": "text", "text": " and "},
						map[string]any{"type": "text", "text": "link", "marks": []any{
							map[string]any{"type": "link", "attrs": map[string]any{"href": "https://example.com"}},
							map[string]any{"type": "em"},
							map[string]any{"type": "strike"},
							map[string]any{"type": "code"},
							map[string]any{"type": "underline"},
							"bad mark",
						}},
						map[string]any{"type": "hardBreak"},
						map[string]any{"type": "emoji", "attrs": map[string]any{"shortName": ":smile:"}},
						map[string]any{"type": "mention", "attrs": map[string]any{"text": "@ann"}},
						map[string]any{"type": "inlineCard", "attrs": map[string]any{"url": "https://card"}},
						"not an item",
					}},
					map[string]any{"type": "mediaSingle", "content": []any{
						map[string]any{"type": "media", "attrs": map[string]any{"alt": "pic.png"}},
						map[string]any{"type": "media", "attrs": map[string]any{}},
					}},
					map[string]any{"type": "bulletList", "content": []any{
						map[string]any{"type": "listItem", "content": []any{
							map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "one"}}},
							map[string]any{"type": "bulletList", "content": []any{
								map[string]any{"type": "listItem", "content": []any{
									map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "one-a"}}},
								}},
							}},
							map[string]any{"type": "orderedList", "content": []any{
								map[string]any{"type": "listItem", "content": []any{
									map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "one-b"}}},
								}},
							}},
						}},
					}},
					map[string]any{"type": "orderedList", "content": []any{
						map[string]any{"type": "listItem", "content": []any{
							map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "step"}}},
						}},
					}},
					map[string]any{"type": "listItem", "content": []any{
						map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "stray"}}},
					}},
					map[string]any{"type": "codeBlock", "attrs": map[string]any{"language": "sh"}, "content": []any{map[string]any{"type": "text", "text": "ls"}}},
					map[string]any{"type": "blockquote", "content": []any{
						map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "quote"}}},
					}},
					map[string]any{"type": "rule"},
					map[string]any{"type": "table", "content": []any{
						map[string]any{"type": "tableRow", "content": []any{
							map[string]any{"type": "tableHeader", "content": []any{
								map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Col"}}},
							}},
						}},
						map[string]any{"type": "notARow"},
					}},
					map[string]any{"type": "panel", "content": []any{
						map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "note"}}},
					}},
					map[string]any{"type": "heading", "content": []any{map[string]any{"type": "text", "text": "H1"}}},
					map[string]any{"type": "mystery", "content": []any{map[string]any{"type": "text", "text": "unknown"}}},
				},
			},
			"assignee":          map[string]any{"displayName": "Ann"},
			"reporter":          map[string]any{"emailAddress": "bob@example.com"},
			"labels":            []any{"backend", "urgent"},
			"customfield_10001": "Team A",
			"customfield_10002": float64(5),
			"customfield_10003": 2.5,
			"customfield_10004": true,
			"customfield_10005": map[string]any{"value": "High"},
			"customfield_10006": []any{map[string]any{"value": "x"}, map[string]any{"name": "y"}, map[string]any{"displayName": "z"}, "w"},
			"customfield_10007": nil,
			"customfield_99999": "unnamed",
			"issuelinks": []any{
				map[string]any{
					"type":         map[string]any{"name": "Blocks", "inward": "is blocked by", "outward": "blocks"},
					"outwardIssue": map[string]any{"key": "PROJ-2", "fields": map[string]any{"summary": "Other"}},
				},
				map[string]any{
					"type":        map[string]any{"name": "Blocks", "inward": "is blocked by", "outward": "blocks"},
					"inwardIssue": map[string]any{"key": "PROJ-3", "fields": map[string]any{"summary": "Blocker"}},
				},
			},
			"subtasks": []any{
				map[string]any{"key": "PROJ-4", "fields": map[string]any{"summary": "Child", "status": map[string]any{"name": "Done"}}},
				map[string]any{"key": "PROJ-5", "fields": map[string]any{"summary": "Child 2"}},
			},
		},
	})
}

func fieldsJSON() string {
	return buildFieldsResponse([]map[string]any{
		buildField("customfield_10001", "Team", true),
		buildField("customfield_10002", "Story Points", true),
		buildField("customfield_10003", "Ratio", true),
		buildField("customfield_10004", "Flag", true),
		buildField("customfield_10005", "Severity", true),
		buildField("customfield_10006", "Multi", true),
		buildField("summary", "Summary", false),
	})
}

func TestRunGetIssue(t *testing.T) {
	t.Run("full output", func(t *testing.T) {
		disableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1": {body: fullIssueJSON(t)},
			"GET /rest/api/3/field":        {body: fieldsJSON()},
		})
		getIssueOpts = getIssueOptions{id: "PROJ-1"}
		defer func() { getIssueOpts = getIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runGetIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{
			"PROJ-1 Fix the bug\n" + strings.Repeat("-", len("PROJ-1 Fix the bug")),
			"Status: In Progress",
			"**bold** and [<u>*~~`link`~~*</u>](https://example.com)\n:smile:@annhttps://card",
			"![pic.png](media)",
			"![media](media)",
			"- one\n\n  - one-a\n\n  1. one-b",
			"1. step",
			"stray",
			"```sh\nls\n```",
			"> quote",
			"---",
			"| Col |\n| --- |",
			"> **INFO**\n> note",
			"# H1",
			"unknown",
			"Assignee: Ann",
			"Reporter: bob@example.com",
			"Labels: backend, urgent",
			"Custom Fields:",
			"  Flag: true",
			"  Multi: x, y, z, w",
			"  Ratio: 2.5",
			"  Severity: High",
			"  Story Points: 5",
			"  Team: Team A",
			"  customfield_99999: unnamed",
			"Linked Issues:",
			"  blocks PROJ-2 Other",
			"  is blocked by PROJ-3 Blocker",
			"Sub-tasks:",
			"  PROJ-4 Child [Done]",
			"  PROJ-5 Child 2\n",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		// custom fields are sorted by name
		if strings.Index(out, "  Flag:") > strings.Index(out, "  Team:") {
			t.Errorf("expected custom fields sorted:\n%s", out)
		}
	})

	t.Run("minimal issue without field names", func(t *testing.T) {
		disableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1": {body: `{"key":"PROJ-1","fields":{"summary":"Plain"}}`},
		})
		getIssueOpts = getIssueOptions{id: "PROJ-1"}
		defer func() { getIssueOpts = getIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runGetIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, notWant := range []string{"Status:", "Assignee:", "Labels:", "Custom Fields:", "Linked Issues:", "Sub-tasks:"} {
			if strings.Contains(out, notWant) {
				t.Errorf("did not expect %q in output:\n%s", notWant, out)
			}
		}
	})

	t.Run("description only", func(t *testing.T) {
		disableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1": {body: `{"key":"PROJ-1","fields":{"description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Only this"}]}]}}}`},
		})
		getIssueOpts = getIssueOptions{id: "PROJ-1", descriptionOnly: true}
		defer func() { getIssueOpts = getIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runGetIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "Only this\n" {
			t.Errorf("unexpected output %q", out)
		}
	})

	t.Run("description only with images", func(t *testing.T) {
		enableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1": {body: `{"key":"PROJ-1","fields":{"description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"With images"}]}]}}}`},
		})
		getIssueOpts = getIssueOptions{id: "PROJ-1", descriptionOnly: true}
		defer func() { getIssueOpts = getIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runGetIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "With images\n" {
			t.Errorf("unexpected output %q", out)
		}
	})

	t.Run("full output with images", func(t *testing.T) {
		enableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1": {body: `{"key":"PROJ-1","fields":{"summary":"S","description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Body"}]}]}}}`},
		})
		getIssueOpts = getIssueOptions{id: "PROJ-1"}
		defer func() { getIssueOpts = getIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runGetIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "\nBody\n") {
			t.Errorf("unexpected output %q", out)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		getIssueOpts = getIssueOptions{id: "PROJ-1"}
		defer func() { getIssueOpts = getIssueOptions{} }()
		if err := runGetIssue(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("view opens browser", func(t *testing.T) {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			t.Skip("fake opener only for darwin and linux")
		}
		setupTestViper()
		defer resetTestViper()
		dir := t.TempDir()
		marker := filepath.Join(dir, "opened.txt")
		script := "#!/bin/sh\necho \"$1\" > \"" + marker + "\"\n"
		for _, name := range []string{"open", "xdg-open"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
				t.Fatalf("write fake opener: %v", err)
			}
		}
		t.Setenv("PATH", dir)
		getIssueOpts = getIssueOptions{id: "PROJ-9", view: true}
		defer func() { getIssueOpts = getIssueOptions{} }()

		out, err := captureStdout(t, func() error { return runGetIssue(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Opening https://testorg.atlassian.net/browse/PROJ-9 in browser") {
			t.Errorf("unexpected output %q", out)
		}

		// the opener runs asynchronously; wait for it so the temp dir can be removed
		deadline := time.Now().Add(5 * time.Second)
		for {
			data, err := os.ReadFile(marker)
			if err == nil && strings.TrimSpace(string(data)) == "https://testorg.atlassian.net/browse/PROJ-9" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("opener was not called with the issue URL (last read %q, err %v)", data, err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}

func TestGetIssueURL(t *testing.T) {
	setupTestViper()
	defer resetTestViper()
	if got := getIssueURL("ABC-1"); got != "https://testorg.atlassian.net/browse/ABC-1" {
		t.Errorf("unexpected URL %q", got)
	}
}

func TestExtractStatusName(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, ""},
		{"wrong type", "x", ""},
		{"missing name", map[string]any{}, ""},
		{"name", map[string]any{"name": "Done"}, "Done"},
	}
	for _, tt := range tests {
		if got := extractStatusName(tt.in); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestExtractUserDisplayName(t *testing.T) {
	tests := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{42, ""},
		{map[string]any{"displayName": "Ann", "emailAddress": "a@x"}, "Ann"},
		{map[string]any{"emailAddress": "a@x"}, "a@x"},
		{map[string]any{}, ""},
	}
	for _, tt := range tests {
		if got := extractUserDisplayName(tt.in); got != tt.want {
			t.Errorf("extractUserDisplayName(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestExtractIssueLinksEdgeCases(t *testing.T) {
	if got := extractIssueLinks("x", "A-1"); got != nil {
		t.Errorf("expected nil for wrong type, got %v", got)
	}
	links := extractIssueLinks([]any{
		"not a map",
		map[string]any{"outwardIssue": map[string]any{"key": "A-2"}},                                            // no type
		map[string]any{"type": map[string]any{"outward": "relates"}},                                            // no issue
		map[string]any{"type": map[string]any{"outward": "self"}, "outwardIssue": map[string]any{"key": "A-1"}}, // self link
		map[string]any{"type": map[string]any{"outward": "relates"}, "outwardIssue": map[string]any{"key": "A-3"}},
	}, "A-1")
	if len(links) != 1 || links[0].key != "A-3" || links[0].linkType != "relates" || links[0].summary != "" {
		t.Errorf("unexpected links %+v", links)
	}
}

func TestFormatCustomFieldValue(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, ""},
		{"string", "s", "s"},
		{"integer float", float64(3), "3"},
		{"fraction", 1.25, "1.25"},
		{"bool", false, "false"},
		{"user", map[string]any{"displayName": "Ann"}, "Ann"},
		{"option", map[string]any{"value": "High"}, "High"},
		{"named", map[string]any{"name": "Sprint 1"}, "Sprint 1"},
		{"other map", map[string]any{"id": "1"}, "map[id:1]"},
		{"empty list", []any{}, ""},
		{"list of unknown", []any{map[string]any{"id": "1"}, 3}, ""},
		{"int", 7, "7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatCustomFieldValue(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGetFieldNameMap(t *testing.T) {
	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/field": {body: fieldsJSON()}})
	m, err := getFieldNameMap(newClient(), getAuthContext())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m["customfield_10001"] != "Team" {
		t.Errorf("expected custom field name, got %v", m)
	}
	if _, ok := m["summary"]; ok {
		t.Error("expected system fields to be excluded")
	}

	useRecordingRouter(t, map[string]mockRoute{"GET /rest/api/3/field": {status: http.StatusInternalServerError, body: `{}`}})
	if _, err := getFieldNameMap(newClient(), getAuthContext()); err == nil {
		t.Error("expected error")
	}
}
