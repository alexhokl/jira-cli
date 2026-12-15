package cmd

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// stubUserLookup replaces lookupUsersByName for a test and counts its calls.
func stubUserLookup(t *testing.T, users map[string][]mentionCandidate) *int {
	t.Helper()
	calls := 0
	original := lookupUsersByName
	lookupUsersByName = func(name string) ([]mentionCandidate, error) {
		calls++
		if name == "fail" {
			return nil, errors.New("lookup failed")
		}
		return users[strings.ToLower(name)], nil
	}
	t.Cleanup(func() { lookupUsersByName = original })
	return &calls
}

func TestResolveMentions(t *testing.T) {
	users := map[string][]mentionCandidate{
		"nick daly": {
			{accountID: "id-nick", displayName: "Nick Daly"},
			{accountID: "id-other", displayName: "Nick Daly Jr"},
		},
		"andy ling": {{accountID: "id-andy", displayName: "Andy Ling"}},
		"sam":       {{accountID: "id-sam1", displayName: "Sam"}, {accountID: "id-sam2", displayName: "Sam"}},
		"bob":       {{accountID: "id-bobby", displayName: "Bobby"}},
	}

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr string
	}{
		{
			name:  "no mention",
			input: "plain @ text with [link](https://example.com)",
			want:  "plain @ text with [link](https://example.com)",
		},
		{
			name:  "single mention",
			input: "@[Nick Daly] hello",
			want:  "@[Nick Daly](accountid:id-nick) hello",
		},
		{
			name:  "case-insensitive name",
			input: "cc: @[nick daly] and @[Andy Ling]",
			want:  "cc: @[nick daly](accountid:id-nick) and @[Andy Ling](accountid:id-andy)",
		},
		{
			name:  "already resolved is kept",
			input: "@[Sam](accountid:id-sam2)",
			want:  "@[Sam](accountid:id-sam2)",
		},
		{
			name:  "inline code is skipped",
			input: "`@[Nobody]` then @[Andy Ling]",
			want:  "`@[Nobody]` then @[Andy Ling](accountid:id-andy)",
		},
		{
			name:  "fenced code is skipped",
			input: "```\n@[Nobody]\n```\n@[Andy Ling]",
			want:  "```\n@[Nobody]\n```\n@[Andy Ling](accountid:id-andy)",
		},
		{
			name:    "no user",
			input:   "@[Nobody Here]",
			wantErr: "no user found",
		},
		{
			name:    "no exact match",
			input:   "@[Bob]",
			wantErr: "similar: Bobby",
		},
		{
			name:    "ambiguous name",
			input:   "@[Sam]",
			wantErr: "2 users share this name",
		},
		{
			name:    "lookup error",
			input:   "@[fail]",
			wantErr: "lookup failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubUserLookup(t, users)
			got, err := resolveMentions(tt.input)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveMentions_CachesLookups(t *testing.T) {
	calls := stubUserLookup(t, map[string][]mentionCandidate{
		"andy ling": {{accountID: "id-andy", displayName: "Andy Ling"}},
	})
	if _, err := resolveMentions("@[Andy Ling]\n@[andy ling] @[Andy Ling]"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if *calls != 1 {
		t.Errorf("lookups = %d, want 1", *calls)
	}
}

func TestParseInlineMarkdown_Mention(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []map[string]any
	}{
		{
			name:  "mention then text",
			input: "@[Nick Daly](accountid:id-nick) hello",
			want: []map[string]any{
				newMentionNode("Nick Daly", "id-nick"),
				{"type": "text", "text": " hello"},
			},
		},
		{
			name:  "mention between code and link",
			input: "`x` @[A B](accountid:id-a) [l](https://e.com)",
			want: []map[string]any{
				{"type": "text", "text": "x", "marks": []map[string]any{{"type": "code"}}},
				{"type": "text", "text": " "},
				newMentionNode("A B", "id-a"),
				{"type": "text", "text": " "},
				{"type": "text", "text": "l", "marks": []map[string]any{{"type": "link", "attrs": map[string]any{"href": "https://e.com"}}}},
			},
		},
		{
			name:  "mention inside code stays code",
			input: "`@[A](accountid:id-a)`",
			want: []map[string]any{
				{"type": "text", "text": "@[A](accountid:id-a)", "marks": []map[string]any{{"type": "code"}}},
			},
		},
		{
			name:  "unresolved mention stays text",
			input: "@[A] b",
			want: []map[string]any{
				{"type": "text", "text": "@[A] b"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseInlineMarkdown(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v\nwant %#v", got, tt.want)
			}
		})
	}
}

func TestConvertMarkdownToADF_MentionInList(t *testing.T) {
	adf := convertMarkdownToADF("- cc: @[Andy Ling](accountid:id-andy)")
	content := adf["content"].([]map[string]any)
	list := content[0]
	if list["type"] != "bulletList" {
		t.Fatalf("type = %v, want bulletList", list["type"])
	}
	found := false
	var walk func(any)
	walk = func(n any) {
		switch v := n.(type) {
		case map[string]any:
			if v["type"] == "mention" {
				found = true
			}
			for _, c := range v {
				walk(c)
			}
		case []map[string]any:
			for _, c := range v {
				walk(c)
			}
		case []any:
			for _, c := range v {
				walk(c)
			}
		}
	}
	walk(adf)
	if !found {
		t.Errorf("no mention node in %#v", adf)
	}
}

func TestConvertADFToEditableMarkdown(t *testing.T) {
	adf := map[string]any{
		"type":    "doc",
		"version": float64(1),
		"content": []any{
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{"type": "mention", "attrs": map[string]any{"id": "id-nick", "text": "@Nick Daly"}},
					map[string]any{"type": "text", "text": " hello"},
				},
			},
		},
	}

	if got, want := convertADFToMarkdown(adf), "@Nick Daly hello\n"; got != want {
		t.Errorf("display markdown = %q, want %q", got, want)
	}

	editable := convertADFToEditableMarkdown(adf)
	if want := "@[Nick Daly](accountid:id-nick) hello\n"; editable != want {
		t.Errorf("editable markdown = %q, want %q", editable, want)
	}

	// The original tree is left unchanged.
	first := adf["content"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
	if first["type"] != "mention" {
		t.Errorf("original tree was modified: %#v", first)
	}

	// Round trip: the editable markdown converts back to the same mention.
	back := convertMarkdownToADF(editable)
	para := back["content"].([]map[string]any)[0]
	inline := para["content"].([]map[string]any)
	if !reflect.DeepEqual(inline[0], newMentionNode("Nick Daly", "id-nick")) {
		t.Errorf("round trip = %#v", inline[0])
	}
}
