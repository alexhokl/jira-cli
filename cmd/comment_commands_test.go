package cmd

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// useFakeEditor installs a fake "editor" program on PATH that records the
// initial file content to seenPath and replaces the file with content.
// It returns the path where the initial content is recorded.
func useFakeEditor(t *testing.T, content string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake editor script requires a POSIX shell")
	}
	dir := t.TempDir()
	seenPath := filepath.Join(dir, "seen.txt")
	script := "#!/bin/sh\ncp \"$1\" \"$FAKE_EDITOR_SEEN\"\nprintf '%s' \"$FAKE_EDITOR_CONTENT\" > \"$1\"\n"
	if err := os.WriteFile(filepath.Join(dir, "editor"), []byte(script), 0o700); err != nil {
		t.Fatalf("write fake editor: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EDITOR", "editor")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("FAKE_EDITOR_SEEN", seenPath)
	t.Setenv("FAKE_EDITOR_CONTENT", content)
	return seenPath
}

// disableKittyGraphics clears the environment variables that enable inline images.
func disableKittyGraphics(t *testing.T) {
	t.Helper()
	for _, name := range []string{"TERM_PROGRAM", "TERM", "GHOSTTY_RESOURCES_DIR", "KITTY_WINDOW_ID"} {
		t.Setenv(name, "")
	}
}

// enableKittyGraphics makes supportsKittyGraphics report true.
func enableKittyGraphics(t *testing.T) {
	t.Helper()
	disableKittyGraphics(t)
	t.Setenv("TERM_PROGRAM", "kitty")
}

// tinyPNG returns the bytes of a 2x2 PNG image.
func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func commentJSON(id, text, author string) string {
	data, _ := json.Marshal(buildComment(id, text, author, "2024-01-15T10:30:00.000+0000"))
	return string(data)
}

func TestRunCreateComment(t *testing.T) {
	t.Run("message flag", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/issue/PROJ-1/comment": {status: http.StatusCreated, body: commentJSON("1", "x", "Ann")},
		})
		createCommentOpts = createCommentOptions{id: "PROJ-1", message: "Hello **world**"}
		defer func() { createCommentOpts = createCommentOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateComment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Comment created") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/issue/PROJ-1/comment")
		if !strings.Contains(string(req.Body), `"type":"doc"`) || !strings.Contains(string(req.Body), `"strong"`) {
			t.Errorf("expected ADF body with bold mark, got %s", req.Body)
		}
	})

	t.Run("from editor", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/api/3/issue/PROJ-1/comment": {status: http.StatusCreated, body: commentJSON("1", "x", "Ann")},
		})
		useFakeEditor(t, "  typed in editor  \n")
		createCommentOpts = createCommentOptions{id: "PROJ-1"}
		defer func() { createCommentOpts = createCommentOptions{} }()

		if _, err := captureStdout(t, func() error { return runCreateComment(nil, nil) }); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/issue/PROJ-1/comment")
		if !strings.Contains(string(req.Body), `"text":"typed in editor"`) {
			t.Errorf("expected editor text in body, got %s", req.Body)
		}
	})

	t.Run("empty editor message", func(t *testing.T) {
		rr := useRecordingRouter(t, nil)
		useFakeEditor(t, "   ")
		createCommentOpts = createCommentOptions{id: "PROJ-1"}
		defer func() { createCommentOpts = createCommentOptions{} }()

		err := runCreateComment(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "cannot be empty") {
			t.Fatalf("expected empty message error, got %v", err)
		}
		if len(rr.requests) != 0 {
			t.Error("expected no requests")
		}
	})

	t.Run("no editor configured", func(t *testing.T) {
		useRecordingRouter(t, nil)
		t.Setenv("EDITOR", "")
		createCommentOpts = createCommentOptions{id: "PROJ-1"}
		defer func() { createCommentOpts = createCommentOptions{} }()
		if err := runCreateComment(nil, nil); err == nil || !strings.Contains(err.Error(), "EDITOR") {
			t.Fatalf("expected editor error, got %v", err)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		createCommentOpts = createCommentOptions{id: "PROJ-1", message: "hi"}
		defer func() { createCommentOpts = createCommentOptions{} }()
		if err := runCreateComment(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRunUpdateComment(t *testing.T) {
	t.Run("edits existing markdown", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "old text", "Ann")},
			"PUT /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "new text", "Ann")},
		})
		seen := useFakeEditor(t, "new text")
		updateCommentOpts = updateCommentOptions{issueID: "PROJ-1", commentID: "7"}
		defer func() { updateCommentOpts = updateCommentOptions{} }()

		out, err := captureStdout(t, func() error { return runUpdateComment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Comment updated") {
			t.Errorf("unexpected output %q", out)
		}
		initial, err := os.ReadFile(seen)
		if err != nil {
			t.Fatalf("read seen file: %v", err)
		}
		if strings.TrimSpace(string(initial)) != "old text" {
			t.Errorf("expected editor to receive existing markdown, got %q", initial)
		}
		req, _ := rr.find(http.MethodPut, "/rest/api/3/issue/PROJ-1/comment/7")
		if !strings.Contains(string(req.Body), `"text":"new text"`) {
			t.Errorf("expected updated text in body, got %s", req.Body)
		}
	})

	t.Run("empty message", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "old", "Ann")},
		})
		useFakeEditor(t, "")
		updateCommentOpts = updateCommentOptions{issueID: "PROJ-1", commentID: "7"}
		defer func() { updateCommentOpts = updateCommentOptions{} }()

		if err := runUpdateComment(nil, nil); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
			t.Fatalf("expected empty error, got %v", err)
		}
		if rr.count(http.MethodPut, "/rest/api/3/issue/PROJ-1/comment/7") != 0 {
			t.Error("expected no PUT")
		}
	})

	t.Run("fetch error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateCommentOpts = updateCommentOptions{issueID: "PROJ-1", commentID: "7"}
		defer func() { updateCommentOpts = updateCommentOptions{} }()
		if err := runUpdateComment(nil, nil); err == nil || !strings.Contains(err.Error(), "failed to fetch existing comment") {
			t.Fatalf("expected fetch error, got %v", err)
		}
	})

	t.Run("unsupported editor", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "old", "Ann")},
		})
		t.Setenv("EDITOR", "notepad-xyz")
		updateCommentOpts = updateCommentOptions{issueID: "PROJ-1", commentID: "7"}
		defer func() { updateCommentOpts = updateCommentOptions{} }()
		if err := runUpdateComment(nil, nil); err == nil || !strings.Contains(err.Error(), "unsupported") {
			t.Fatalf("expected editor error, got %v", err)
		}
	})

	t.Run("put error", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "old", "Ann")},
			"PUT /rest/api/3/issue/PROJ-1/comment/7": {status: http.StatusForbidden, body: `{"errorMessages":["denied"]}`},
		})
		useFakeEditor(t, "new")
		updateCommentOpts = updateCommentOptions{issueID: "PROJ-1", commentID: "7"}
		defer func() { updateCommentOpts = updateCommentOptions{} }()
		if err := runUpdateComment(nil, nil); err == nil || !strings.Contains(err.Error(), "denied") {
			t.Fatalf("expected error with body, got %v", err)
		}
	})
}

func TestGetMessageFromEditor(t *testing.T) {
	useFakeEditor(t, "\n hello \n")
	msg, err := getMessageFromEditor()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msg != "hello" {
		t.Errorf("expected trimmed message, got %q", msg)
	}

	t.Setenv("EDITOR", "")
	if _, err := getMessageFromEditor(); err == nil {
		t.Error("expected error without EDITOR")
	}
}

func TestRunGetComment(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		disableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "Looks good", "Ann")},
		})
		getCommentOpts = getCommentOptions{id: "PROJ-1", commentID: "7"}
		defer func() { getCommentOpts = getCommentOptions{} }()

		out, err := captureStdout(t, func() error { return runGetComment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "[7] Ann - 2024-01-15") || !strings.Contains(out, "Looks good") {
			t.Errorf("unexpected output %q", out)
		}
	})

	t.Run("comment only", func(t *testing.T) {
		disableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "Body only", "Ann")},
		})
		getCommentOpts = getCommentOptions{id: "PROJ-1", commentID: "7", commentOnly: true}
		defer func() { getCommentOpts = getCommentOptions{} }()

		out, err := captureStdout(t, func() error { return runGetComment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "Body only\n\n" && out != "Body only\n" {
			t.Errorf("unexpected output %q", out)
		}
	})

	jsonCases := []struct {
		name   string
		author map[string]any
		want   string
	}{
		{"display name", map[string]any{"displayName": "Ann"}, "Ann"},
		{"email fallback", map[string]any{"emailAddress": "ann@example.com"}, "ann@example.com"},
		{"account fallback", map[string]any{"accountId": "acc-1"}, "acc-1"},
	}
	for _, tt := range jsonCases {
		t.Run("json "+tt.name, func(t *testing.T) {
			c := buildComment("7", "x", "", "2024-01-15T10:30:00.000+0000")
			c["author"] = tt.author
			useRecordingRouter(t, map[string]mockRoute{
				"GET /rest/api/3/issue/PROJ-1/comment/7": {body: toJSON(t, c)},
			})
			getCommentOpts = getCommentOptions{id: "PROJ-1", commentID: "7", format: "json"}
			defer func() { getCommentOpts = getCommentOptions{} }()

			out, err := captureStdout(t, func() error { return runGetComment(nil, nil) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var got commentOutput
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("invalid JSON %q: %v", out, err)
			}
			if got.ID != "7" || got.Author != tt.want || got.Body == nil {
				t.Errorf("unexpected output %+v", got)
			}
		})
	}

	t.Run("images with attachment lookup failure", func(t *testing.T) {
		enableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment/7": {body: commentJSON("7", "hi", "Ann")},
		})
		getCommentOpts = getCommentOptions{id: "PROJ-1", commentID: "7"}
		defer func() { getCommentOpts = getCommentOptions{} }()

		out, err := captureStdout(t, func() error { return runGetComment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Warning: could not fetch attachments") || !strings.Contains(out, "hi") {
			t.Errorf("unexpected output %q", out)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		getCommentOpts = getCommentOptions{id: "PROJ-1", commentID: "7"}
		defer func() { getCommentOpts = getCommentOptions{} }()
		if err := runGetComment(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

// mediaCommentBody returns an ADF document containing text, lists and media.
func mediaCommentBody() map[string]any {
	media := func(alt string) map[string]any {
		attrs := map[string]any{"id": "uuid", "type": "file"}
		if alt != "" {
			attrs["alt"] = alt
		}
		return map[string]any{"type": "media", "attrs": attrs}
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	para := func(s string) map[string]any {
		return map[string]any{"type": "paragraph", "content": []any{text(s)}}
	}
	return map[string]any{
		"type":    "doc",
		"version": 1,
		"content": []any{
			para("Intro"),
			map[string]any{"type": "mediaSingle", "content": []any{media("shot.png")}},
			map[string]any{"type": "mediaGroup", "content": []any{media("doc.pdf"), media(""), map[string]any{"type": "media"}}},
			map[string]any{"type": "mediaSingle", "content": []any{media("missing.png")}},
			map[string]any{"type": "mediaSingle", "content": []any{media("broken.png")}},
			map[string]any{"type": "heading", "attrs": map[string]any{"level": float64(2)}, "content": []any{text("Title")}},
			map[string]any{"type": "bulletList", "content": []any{
				map[string]any{"type": "listItem", "content": []any{
					para("item"),
					map[string]any{"type": "orderedList", "content": []any{
						map[string]any{"type": "listItem", "content": []any{para("nested")}},
					}},
					map[string]any{"type": "bulletList", "content": []any{
						map[string]any{"type": "listItem", "content": []any{para("deep")}},
					}},
					map[string]any{"type": "mediaSingle", "content": []any{media("doc.pdf")}},
				}},
				"not a map",
			}},
			map[string]any{"type": "orderedList", "content": []any{
				map[string]any{"type": "listItem", "content": []any{para("first"), "junk"}},
			}},
			map[string]any{"type": "listItem", "content": []any{para("loose item")}},
			map[string]any{"type": "codeBlock", "attrs": map[string]any{"language": "go"}, "content": []any{text("x := 1")}},
			map[string]any{"type": "blockquote", "content": []any{para("quoted")}},
			map[string]any{"type": "rule"},
			map[string]any{"type": "table", "content": []any{
				map[string]any{"type": "tableRow", "content": []any{
					map[string]any{"type": "tableHeader", "content": []any{para("H")}},
				}},
				map[string]any{"type": "tableRow", "content": []any{
					map[string]any{"type": "tableCell", "content": []any{para("C")}},
				}},
			}},
			map[string]any{"type": "panel", "attrs": map[string]any{"panelType": "warning"}, "content": []any{para("careful")}},
			map[string]any{"type": "expand", "attrs": map[string]any{"title": "More"}, "content": []any{para("hidden")}},
			map[string]any{"type": "unknownBlock", "content": []any{text("fallback")}},
			"not a block",
		},
	}
}

func TestRunListComments(t *testing.T) {
	comments := func(t *testing.T) string {
		return buildCommentsResponse([]map[string]any{
			buildComment("1", "first comment", "Ann", "2024-01-15T10:30:00.000+0000"),
			buildComment("2", "second comment", "Bob", "2024-01-16T10:30:00.000+0000"),
		}, 0, 50, 2)
	}

	t.Run("text newest first", func(t *testing.T) {
		disableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment": {body: comments(t)},
		})
		listCommentsOpts = listCommentsOptions{id: "PROJ-1"}
		defer func() { listCommentsOpts = listCommentsOptions{} }()

		out, err := captureStdout(t, func() error { return runListComments(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		first := strings.Index(out, "first comment")
		second := strings.Index(out, "second comment")
		if first < 0 || second < 0 || second > first {
			t.Errorf("expected newest comment first:\n%s", out)
		}
		if !strings.Contains(out, "[2] Bob") {
			t.Errorf("expected header line:\n%s", out)
		}
	})

	t.Run("json", func(t *testing.T) {
		c := buildComment("3", "x", "", "2024-01-15T10:30:00.000+0000")
		c["author"] = map[string]any{"emailAddress": "e@example.com"}
		c2 := buildComment("4", "y", "", "2024-01-15T10:30:00.000+0000")
		c2["author"] = map[string]any{"accountId": "acc"}
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment": {body: buildCommentsResponse([]map[string]any{
				buildComment("1", "a", "Ann", "2024-01-15T10:30:00.000+0000"), c, c2,
			}, 0, 50, 3)},
		})
		listCommentsOpts = listCommentsOptions{id: "PROJ-1", format: "json"}
		defer func() { listCommentsOpts = listCommentsOptions{} }()

		out, err := captureStdout(t, func() error { return runListComments(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []commentOutput
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 3 {
			t.Fatalf("unexpected JSON %q (err %v)", out, err)
		}
		if items[0].Author != "Ann" || items[1].Author != "e@example.com" || items[2].Author != "acc" {
			t.Errorf("unexpected authors %+v", items)
		}
	})

	t.Run("empty", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment": {body: buildCommentsResponse(nil, 0, 50, 0)},
		})
		listCommentsOpts = listCommentsOptions{id: "PROJ-1"}
		defer func() { listCommentsOpts = listCommentsOptions{} }()
		out, err := captureStdout(t, func() error { return runListComments(nil, nil) })
		if err != nil || !strings.Contains(out, "No comments found") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	t.Run("attachment failure warns", func(t *testing.T) {
		enableKittyGraphics(t)
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/api/3/issue/PROJ-1/comment": {body: comments(t)},
		})
		listCommentsOpts = listCommentsOptions{id: "PROJ-1"}
		defer func() { listCommentsOpts = listCommentsOptions{} }()
		out, err := captureStdout(t, func() error { return runListComments(nil, nil) })
		if err != nil || !strings.Contains(out, "Warning: could not fetch attachments") {
			t.Errorf("unexpected %q (err %v)", out, err)
		}
	})

	t.Run("images displayed inline", func(t *testing.T) {
		enableKittyGraphics(t)
		pngData := tinyPNG(t)
		var serverURL string
		server := useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/rest/api/3/issue/PROJ-1/comment":
				c := buildComment("1", "", "Ann", "2024-01-15T10:30:00.000+0000")
				c["body"] = mediaCommentBody()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(buildCommentsResponse([]map[string]any{c}, 0, 50, 1)))
			case "/rest/api/3/issue/PROJ-1":
				if r.URL.Query().Get("fields") != "attachment" {
					t.Errorf("expected fields=attachment, got %q", r.URL.RawQuery)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(toJSON(t, map[string]any{
					"key": "PROJ-1",
					"fields": map[string]any{"attachment": []any{
						map[string]any{"id": "100", "filename": "shot.png", "mimeType": "image/png", "content": serverURL + "/content/100"},
						map[string]any{"id": "101", "filename": "doc.pdf", "mimeType": "application/pdf", "content": serverURL + "/content/101"},
						map[string]any{"id": "102", "filename": "broken.png", "mimeType": "image/png", "content": serverURL + "/content/102"},
						"not a map",
					}},
				})))
			case "/content/100":
				if user, pass, ok := r.BasicAuth(); !ok || user != "test@example.com" || pass != "test-api-key" {
					t.Errorf("expected basic auth on image download")
				}
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(pngData)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		serverURL = server.URL
		listCommentsOpts = listCommentsOptions{id: "PROJ-1"}
		defer func() { listCommentsOpts = listCommentsOptions{} }()

		out, err := captureStdout(t, func() error { return runListComments(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{
			"Intro",
			"\x1b_Ga=T,f=100,m=0;",
			serverURL + "/content/100",
			"![doc.pdf](media)",
			"![media](media)",
			"![missing.png](media)",
			"![broken.png](media) (failed to load)",
			"## Title",
			"- item\n  1. nested\n  - deep\n",
			"1. first",
			"loose item",
			"```go\nx := 1\n```",
			"> quoted",
			"---",
			"| H |",
			"| C |",
			":::warning\ncareful\n:::",
			"**More**",
			"  hidden",
			"fallback",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%q", want, out)
			}
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		listCommentsOpts = listCommentsOptions{id: "PROJ-1"}
		defer func() { listCommentsOpts = listCommentsOptions{} }()
		if err := runListComments(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestBuildAttachmentMaps(t *testing.T) {
	tests := []struct {
		name       string
		fields     map[string]any
		wantByID   int
		wantByName int
	}{
		{"no attachment field", map[string]any{}, 0, 0},
		{"wrong type", map[string]any{"attachment": "x"}, 0, 0},
		{"entries", map[string]any{"attachment": []any{
			map[string]any{"id": "1", "filename": "a.png", "mimeType": "image/png", "content": "u"},
			map[string]any{"filename": "b.png"},
			map[string]any{"id": "3"},
		}}, 2, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useRecordingRouter(t, map[string]mockRoute{
				"GET /rest/api/3/issue/PROJ-1": {body: toJSON(t, map[string]any{"key": "PROJ-1", "fields": tt.fields})},
			})
			maps, err := buildAttachmentMaps(newClient(), getAuthContext(), "PROJ-1")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(maps.byID) != tt.wantByID || len(maps.byFilename) != tt.wantByName {
				t.Errorf("got %d by id, %d by name", len(maps.byID), len(maps.byFilename))
			}
		})
	}
}

func TestFetchAndDisplayImage(t *testing.T) {
	pngData := tinyPNG(t)
	server := useMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write(pngData)
		case "/garbage":
			_, _ = w.Write([]byte("not an image"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := captureStdout(t, func() error { return fetchAndDisplayImage(server.URL + "/ok") })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(out, "\x1b_Ga=T,f=100,m=0;") {
		t.Errorf("unexpected kitty output %q", out)
	}

	if err := fetchAndDisplayImage(server.URL + "/missing"); err == nil || !strings.Contains(err.Error(), "status 404") {
		t.Errorf("expected status error, got %v", err)
	}
	if err := fetchAndDisplayImage(server.URL + "/garbage"); err == nil || !strings.Contains(err.Error(), "failed to decode image") {
		t.Errorf("expected decode error, got %v", err)
	}
	if err := fetchAndDisplayImage("://bad-url"); err == nil {
		t.Error("expected request error")
	}
}
