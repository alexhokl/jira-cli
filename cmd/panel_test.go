package cmd

import (
	"encoding/json"
	"testing"
)

// getPanel asserts the doc's first node is a panel and returns it.
func getPanel(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	content, ok := doc["content"].([]map[string]any)
	if !ok || len(content) == 0 {
		t.Fatalf("expected at least one content node, got %v", doc["content"])
	}
	node := content[0]
	if node["type"] != "panel" {
		t.Fatalf("expected node type 'panel', got %q", node["type"])
	}
	return node
}

func TestConvertMarkdownToADF_PanelTypes(t *testing.T) {
	for _, pt := range panelTypes {
		t.Run(pt, func(t *testing.T) {
			doc := convertMarkdownToADF(":::" + pt + "\nBody\n:::")
			node := getPanel(t, doc)
			attrs, _ := node["attrs"].(map[string]any)
			if attrs["panelType"] != pt {
				t.Errorf("expected panelType %q, got %v", pt, attrs["panelType"])
			}
			inner, _ := node["content"].([]map[string]any)
			if len(inner) != 1 || inner[0]["type"] != "paragraph" {
				t.Fatalf("expected one paragraph child, got %v", inner)
			}
		})
	}
}

func TestConvertMarkdownToADF_Panel(t *testing.T) {
	tests := []struct {
		name  string
		input string
		check func(t *testing.T, doc map[string]any)
	}{
		{
			name:  "title becomes a bold first paragraph",
			input: ":::info TLDR\nThe short version.\n:::",
			check: func(t *testing.T, doc map[string]any) {
				inner, _ := getPanel(t, doc)["content"].([]map[string]any)
				if len(inner) != 2 {
					t.Fatalf("expected 2 child nodes, got %d", len(inner))
				}
				title, _ := inner[0]["content"].([]map[string]any)
				if len(title) != 1 || title[0]["text"] != "TLDR" {
					t.Fatalf("expected title text TLDR, got %v", title)
				}
				marks, _ := title[0]["marks"].([]map[string]any)
				if len(marks) != 1 || marks[0]["type"] != "strong" {
					t.Errorf("expected strong mark on title, got %v", marks)
				}
			},
		},
		{
			name:  "list inside the body",
			input: ":::warning\n- one\n- two\n:::",
			check: func(t *testing.T, doc map[string]any) {
				inner, _ := getPanel(t, doc)["content"].([]map[string]any)
				if len(inner) != 1 || inner[0]["type"] != "bulletList" {
					t.Fatalf("expected one bulletList child, got %v", inner)
				}
			},
		},
		{
			name:  "missing closing fence captures until end of input",
			input: ":::note\nline one\nline two",
			check: func(t *testing.T, doc map[string]any) {
				inner, _ := getPanel(t, doc)["content"].([]map[string]any)
				if len(inner) != 2 {
					t.Fatalf("expected 2 child nodes, got %d", len(inner))
				}
			},
		},
		{
			name:  "content after the panel",
			input: ":::info TLDR\nShort.\n:::\n\nDetails.",
			check: func(t *testing.T, doc map[string]any) {
				content, _ := doc["content"].([]map[string]any)
				if len(content) != 2 || content[1]["type"] != "paragraph" {
					t.Fatalf("expected panel then paragraph, got %v", content)
				}
			},
		},
		{
			name:  "unknown type stays a paragraph",
			input: ":::foo\nBody\n:::",
			check: func(t *testing.T, doc map[string]any) {
				content, _ := doc["content"].([]map[string]any)
				if len(content) == 0 || content[0]["type"] != "paragraph" {
					t.Fatalf("expected paragraph, got %v", content)
				}
			},
		},
		{
			name:  "type prefix without a space is not a panel",
			input: ":::infobox\nBody\n:::",
			check: func(t *testing.T, doc map[string]any) {
				content, _ := doc["content"].([]map[string]any)
				if len(content) == 0 || content[0]["type"] != "paragraph" {
					t.Fatalf("expected paragraph, got %v", content)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.check(t, convertMarkdownToADF(tc.input))
		})
	}
}

func TestConvertADFToMarkdown_Panel(t *testing.T) {
	input := adfDoc(map[string]any{
		"type":    "panel",
		"attrs":   map[string]any{"panelType": "success"},
		"content": []any{adfParagraph("All good."), adfParagraph("Really.")},
	})
	expected := ":::success\nAll good.\nReally.\n:::\n"
	if got := convertADFToMarkdown(input); got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

// TestPanelRoundTrip converts markdown to ADF, through JSON as the API returns
// it, and back, checking the panel survives as the same :::info block.
func TestPanelRoundTrip(t *testing.T) {
	markdown := ":::info\nThe short version.\n:::"
	raw, err := json.Marshal(convertMarkdownToADF(markdown))
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	expected := markdown + "\n"
	if got := convertADFToMarkdown(decoded); got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}
