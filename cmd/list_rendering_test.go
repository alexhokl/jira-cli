package cmd

import (
	"strings"
	"testing"
)

func TestConvertListItems_NestedListsHaveNoBlankLine(t *testing.T) {
	text := func(s string) any { return map[string]any{"type": "text", "text": s} }
	para := func(s string) any { return map[string]any{"type": "paragraph", "content": []any{text(s)}} }
	item := func(content ...any) any { return map[string]any{"type": "listItem", "content": content} }
	bullet := func(items ...any) map[string]any { return map[string]any{"type": "bulletList", "content": items} }
	ordered := func(items ...any) map[string]any { return map[string]any{"type": "orderedList", "content": items} }

	tests := []struct {
		name    string
		list    map[string]any
		ordered bool
		want    string
	}{
		{
			name: "parent with nested bullet list",
			list: bullet(item(para("parent"), bullet(item(para("child")))), item(para("next"))),
			want: "- parent\n  - child\n- next\n",
		},
		{
			name: "two sibling nested lists",
			list: bullet(item(para("parent"), bullet(item(para("a"))), ordered(item(para("b"))))),
			want: "- parent\n  - a\n  1. b\n",
		},
		{
			name:    "list item starting with a nested list",
			list:    ordered(item(bullet(item(para("only child"))))),
			ordered: true,
			want:    "1. \n  - only child\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got strings.Builder
			convertListItems(tt.list, &got, 0, tt.ordered)
			if got.String() != tt.want {
				t.Errorf("convertListItems:\n got %q\nwant %q", got.String(), tt.want)
			}

			var gotWithImages strings.Builder
			convertListItemsWithImages(tt.list, &gotWithImages, 0, tt.ordered, nil)
			if gotWithImages.String() != tt.want {
				t.Errorf("convertListItemsWithImages:\n got %q\nwant %q", gotWithImages.String(), tt.want)
			}
		})
	}
}
