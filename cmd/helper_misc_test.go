package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/alexhokl/jira-cli/swagger_software"
)

func TestRunCreateAttachment(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	response := `[{"id":"7","filename":"a.txt","size":5}]`

	t.Run("invalid format", func(t *testing.T) {
		createAttachmentOpts = createAttachmentOptions{id: "PROJ-1", files: []string{file}, format: "xml"}
		defer func() { createAttachmentOpts = createAttachmentOptions{} }()
		if err := runCreateAttachment(nil, nil); err == nil || !strings.Contains(err.Error(), `invalid format "xml"`) {
			t.Errorf("expected format error, got %v", err)
		}
	})

	t.Run("table", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/issue/PROJ-1/attachments": {body: response}})
		createAttachmentOpts = createAttachmentOptions{id: "PROJ-1", files: []string{file}, format: "table"}
		defer func() { createAttachmentOpts = createAttachmentOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateAttachment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "ID  FILENAME  SIZE") || !strings.Contains(out, "7   a.txt     5") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPost, "/rest/api/3/issue/PROJ-1/attachments")
		if !bytes.Contains(req.Body, []byte("hello")) {
			t.Errorf("expected file content in multipart body")
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{"POST /rest/api/3/issue/PROJ-1/attachments": {body: response}})
		createAttachmentOpts = createAttachmentOptions{id: "PROJ-1", files: []string{file}, format: "json"}
		defer func() { createAttachmentOpts = createAttachmentOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateAttachment(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var items []map[string]any
		if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 1 || items[0]["id"] != "7" {
			t.Errorf("unexpected JSON %q (err %v)", out, err)
		}
	})

	t.Run("upload error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		createAttachmentOpts = createAttachmentOptions{id: "PROJ-1", files: []string{file}, format: "table"}
		defer func() { createAttachmentOpts = createAttachmentOptions{} }()
		if err := runCreateAttachment(nil, nil); err == nil || !strings.Contains(err.Error(), "404") {
			t.Errorf("expected upload error, got %v", err)
		}
	})
}

func TestConvertMarkdownToADF_InlineAndLists(t *testing.T) {
	doc := convertMarkdownToADF(strings.Join([]string{
		"Text with `code` and [a link](https://example.com) then **bold**, *em* and ~~gone~~.",
		"Unclosed `tick and [bracket and **star and ~~tilde",
		"",
		"- top",
		"  1. nested ordered",
		"  2. second",
		"* star item",
		"    - deeper", // indent jump of two levels starts a nested list
		"",
		"1. one",
		"2. two",
		"  - nested bullet",
	}, "\n"))

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got := string(data)
	for _, want := range []string{
		`{"marks":[{"type":"code"}],"text":"code","type":"text"}`,
		`{"marks":[{"attrs":{"href":"https://example.com"},"type":"link"}],"text":"a link","type":"text"}`,
		`{"marks":[{"type":"strong"}],"text":"bold","type":"text"}`,
		`{"marks":[{"type":"em"}],"text":"em","type":"text"}`,
		`{"marks":[{"type":"strike"}],"text":"gone","type":"text"}`,
		`"text":"Unclosed `,
		`"type":"bulletList"`,
		`"type":"orderedList"`,
		`"text":"nested ordered"`,
		`"text":"deeper"`,
		`"text":"nested bullet"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %s in ADF:\n%s", want, got)
		}
	}
}

func TestParseFormattedTextEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", "null"},
		{"double star not italic", "a ** b", `[{"text":"a ** b","type":"text"}]`},
		{"italic followed by star", "*x** y", `[{"text":"*x** y","type":"text"}]`},
		{"trailing star", "end*", `[{"text":"end*","type":"text"}]`},
		{"text before strike", "pre ~~s~~ post", `[{"text":"pre ","type":"text"},{"marks":[{"type":"strike"}],"text":"s","type":"text"},{"text":" post","type":"text"}]`},
		{"text before italic", "a *b*", `[{"text":"a ","type":"text"},{"marks":[{"type":"em"}],"text":"b","type":"text"}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, _ := json.Marshal(parseFormattedText(tt.in))
			if string(data) != tt.want {
				t.Errorf("got %s, want %s", data, tt.want)
			}
		})
	}
}

func TestParseInlineMarkdownEdgeCases(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", "null"},
		{"[text] no url", `[{"text":"[text] no url","type":"text"}]`},
		{"[text](unclosed", `[{"text":"[text](unclosed","type":"text"}]`},
		{"x [l](u) y", `[{"text":"x ","type":"text"},{"marks":[{"attrs":{"href":"u"},"type":"link"}],"text":"l","type":"text"},{"text":" y","type":"text"}]`},
	}
	for _, tt := range tests {
		data, _ := json.Marshal(parseInlineMarkdown(tt.in))
		if string(data) != tt.want {
			t.Errorf("parseInlineMarkdown(%q) = %s, want %s", tt.in, data, tt.want)
		}
	}
}

func TestParseInlineMarkdownOrder(t *testing.T) {
	code := func(s string) string { return `{"marks":[{"type":"code"}],"text":"` + s + `","type":"text"}` }
	link := func(s, u string) string {
		return `{"marks":[{"attrs":{"href":"` + u + `"},"type":"link"}],"text":"` + s + `","type":"text"}`
	}
	plain := func(s string) string { return `{"text":"` + s + `","type":"text"}` }
	em := func(s string) string { return `{"marks":[{"type":"em"}],"text":"` + s + `","type":"text"}` }

	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"link before code", "[l](u) and `c`", []string{link("l", "u"), plain(" and "), code("c")}},
		{"code before link", "`c` and [l](u)", []string{code("c"), plain(" and "), link("l", "u")}},
		{"links between code spans", "`a` [l1](u1), [l2](u2) (note) `b`.", []string{code("a"), plain(" "), link("l1", "u1"), plain(", "), link("l2", "u2"), plain(" (note) "), code("b"), plain(".")}},
		{"formatting before a link followed by code", "*e* [l](u) `c`", []string{em("e"), plain(" "), link("l", "u"), plain(" "), code("c")}},
		{"link inside code stays code", "`[l](u)`", []string{code("[l](u)")}},
		{"code inside link text stays text", "[a `b`](u)", []string{link("a `b`", "u")}},
		{"bracket before the link", "see [note] and [l](u)", []string{plain("see [note] and "), link("l", "u")}},
		{"nested bracket", "[a [l](u)", []string{plain("[a "), link("l", "u")}},
		{"balanced parentheses in url", "[w](https://e.org/A_(b)) end", []string{link("w", "https://e.org/A_(b)"), plain(" end")}},
		{"unclosed url keeps later link", "[a](x [l](u)", []string{plain("[a](x "), link("l", "u")}},
		{"empty link text", "[](u) x", []string{plain("[](u) x")}},
		{"empty url", "[l]() x", []string{plain("[l]() x")}},
		{"empty code span", "a `` b", []string{plain("a `` b")}},
		{"unclosed backtick keeps link", "`a [l](u)", []string{plain("`a "), link("l", "u")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(parseInlineMarkdown(tt.in))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			want := "[" + strings.Join(tt.want, ",") + "]"
			if string(data) != want {
				t.Errorf("parseInlineMarkdown(%q)\n got %s\nwant %s", tt.in, data, want)
			}
		})
	}
}

func TestParseFormattedTextOrderAndSpacing(t *testing.T) {
	mark := func(m, s string) string { return `{"marks":[{"type":"` + m + `"}],"text":"` + s + `","type":"text"}` }
	plain := func(s string) string { return `{"text":"` + s + `","type":"text"}` }

	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"italic before bold", "*a* and **b**", []string{mark("em", "a"), plain(" and "), mark("strong", "b")}},
		{"strike before bold", "~~a~~ **b**", []string{mark("strike", "a"), plain(" "), mark("strong", "b")}},
		{"italic before strike", "*a* ~~b~~", []string{mark("em", "a"), plain(" "), mark("strike", "b")}},
		{"spaced asterisks stay plain", "a * b * c", []string{plain("a * b * c")}},
		{"space after opening", "** a** x", []string{plain("** a** x")}},
		{"space before closing", "~~a ~~ x", []string{plain("~~a ~~ x")}},
		{"failed bold then italic", "**a *b*", []string{plain("**a "), mark("em", "b")}},
		{"empty bold", "**** x", []string{plain("**** x")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(parseFormattedText(tt.in))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			want := "[" + strings.Join(tt.want, ",") + "]"
			if string(data) != want {
				t.Errorf("parseFormattedText(%q)\n got %s\nwant %s", tt.in, data, want)
			}
		})
	}
}

// A list item from a real Jira field: before the fix, every link in it was
// left as plain text because a code span followed it.
func TestConvertMarkdownToADF_LinksBeforeCode(t *testing.T) {
	doc := convertMarkdownToADF("- PR 21c: [web #9400](https://b.org/web/9400), [main #15168](https://b.org/main/15168) (`apply_ingress()` drops the annotation) removed `cert-manager.io/cluster-issuer`.")

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got := string(data)
	for _, want := range []string{
		`{"marks":[{"attrs":{"href":"https://b.org/web/9400"},"type":"link"}],"text":"web #9400","type":"text"}`,
		`{"marks":[{"attrs":{"href":"https://b.org/main/15168"},"type":"link"}],"text":"main #15168","type":"text"}`,
		`{"marks":[{"type":"code"}],"text":"apply_ingress()","type":"text"}`,
		`{"marks":[{"type":"code"}],"text":"cert-manager.io/cluster-issuer","type":"text"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %s in ADF:\n%s", want, got)
		}
	}
	if strings.Contains(got, "](https://") {
		t.Errorf("link syntax left as text:\n%s", got)
	}
}

func TestFindClosingParen(t *testing.T) {
	tests := []struct {
		in    string
		start int
		want  int
	}{
		{"(abc)", 1, 4},
		{"(a(b)c)", 1, 6},
		{"(a(b", 1, -1},
		{"()", 1, 1},
	}
	for _, tt := range tests {
		if got := findClosingParen(tt.in, tt.start); got != tt.want {
			t.Errorf("findClosingParen(%q, %d) = %d, want %d", tt.in, tt.start, got, tt.want)
		}
	}
}

func TestListHelpers(t *testing.T) {
	ordered := map[string]bool{"1. a": true, "12. b": true, "1.a": false, ". a": false, "a. b": false, "1.": false}
	for in, want := range ordered {
		if got := isOrderedListItem(in); got != want {
			t.Errorf("isOrderedListItem(%q) = %v, want %v", in, got, want)
		}
	}
	indents := map[string]int{"- a": 0, "  - a": 1, "\t- a": 1, "    - a": 2, " \t- a": 1}
	for in, want := range indents {
		if got := getListIndent(in); got != want {
			t.Errorf("getListIndent(%q) = %d, want %d", in, got, want)
		}
	}

	items, next := parseList([]string{"- a", "not a list item"}, 0, false)
	if len(items) != 1 || next != 1 {
		t.Errorf("expected list to stop at non-item line, got %d items, next %d", len(items), next)
	}
	items, next = parseList([]string{"  - a", "- outdented"}, 0, false)
	if len(items) != 1 || next != 1 {
		t.Errorf("expected list to stop at outdent, got %d items, next %d", len(items), next)
	}
}

func TestExtractProjectKeyFromIssueKeyNoDash(t *testing.T) {
	if got := extractProjectKeyFromIssueKey("PROJ"); got != "PROJ" {
		t.Errorf("got %q", got)
	}
}

func TestWrapAPIError(t *testing.T) {
	if wrapAPIError(nil) != nil {
		t.Error("expected nil for nil error")
	}
	plain := errors.New("plain")
	if wrapAPIError(plain) != plain {
		t.Error("expected plain error to pass through")
	}

	// a software API error with a body includes the body
	useRecordingRouter(t, map[string]mockRoute{
		"GET /rest/agile/1.0/sprint/1": {status: http.StatusBadRequest, body: `{"errorMessages":["software failure"]}`},
	})
	_, err := newSoftwareClient().SprintAPI.GetSprint(getSoftwareAuthContext(), 1).Execute()
	var softwareErr *swagger_software.GenericOpenAPIError
	if !errors.As(err, &softwareErr) {
		t.Fatalf("expected software API error, got %T", err)
	}
	if wrapped := wrapAPIError(err); !strings.Contains(wrapped.Error(), "software failure") {
		t.Errorf("expected body in wrapped error, got %v", wrapped)
	}
}

func TestClientConfigurationUsesOrganization(t *testing.T) {
	setupTestViper()
	defer resetTestViper()
	prev := overrideServerURL
	overrideServerURL = ""
	defer func() { overrideServerURL = prev }()

	if got := getConfiguration().Servers[0].URL; got != "https://testorg.atlassian.net" {
		t.Errorf("unexpected platform URL %q", got)
	}
	if got := getSoftwareConfiguration().Servers[0].URL; got != "https://testorg.atlassian.net" {
		t.Errorf("unexpected software URL %q", got)
	}
}

func TestLegacyTabWriter(t *testing.T) {
	out, err := captureStdout(t, func() error {
		w := legacyTabWriter()
		_, _ = w.Write([]byte("a\tb\nlonger\tc\n"))
		return w.Flush()
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "a       b\nlonger  c\n" {
		t.Errorf("unexpected output %q", out)
	}
}

func TestTableWriterFlush(t *testing.T) {
	var buf bytes.Buffer
	w := newTableWriter(&buf, 4, 1)
	w.flush() // no rows: no output
	w.row("\x1b[33mab\x1b[0m", "x")
	w.row("abcdef", "y", "extra")
	w.flush()
	got := stripAnsi(buf.String())
	if got != "ab     x\nabcdef y    extra\n" {
		t.Errorf("unexpected table %q", got)
	}
}

func TestSupportsKittyGraphics(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"none", nil, false},
		{"ghostty program", map[string]string{"TERM_PROGRAM": "Ghostty"}, true},
		{"wezterm program", map[string]string{"TERM_PROGRAM": "WezTerm"}, true},
		{"kitty term", map[string]string{"TERM": "xterm-kitty"}, true},
		{"ghostty resources", map[string]string{"GHOSTTY_RESOURCES_DIR": "/x"}, true},
		{"kitty window", map[string]string{"KITTY_WINDOW_ID": "1"}, true},
		{"other", map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TERM": "xterm-256color"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			disableKittyGraphics(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if got := supportsKittyGraphics(); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDisplayImageKitty(t *testing.T) {
	t.Run("large image is chunked", func(t *testing.T) {
		// random-ish pixels so the PNG is larger than one 4096 byte chunk
		var buf bytes.Buffer
		if err := encodePNG(&buf, newNoisyImage(1200, 600)); err != nil {
			t.Fatal(err)
		}
		img := buf.Bytes()

		out, err := captureStdout(t, func() error { return displayImageFromReader(bytes.NewReader(img)) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasPrefix(out, "\x1b_Ga=T,f=100,m=1;") || !strings.Contains(out, "\x1b_Gm=0;") {
			t.Errorf("expected chunked kitty output, got prefix %q", out[:min(len(out), 40)])
		}
	})

	t.Run("jpeg and gif are accepted", func(t *testing.T) {
		for name, data := range map[string][]byte{"jpeg": jpegBytes(t), "gif": gifBytes(t)} {
			if _, err := captureStdout(t, func() error { return displayImageKitty(data) }); err != nil {
				t.Errorf("%s: unexpected error: %v", name, err)
			}
		}
	})

	t.Run("invalid data", func(t *testing.T) {
		if err := displayImageKitty([]byte("nope")); err == nil {
			t.Error("expected decode error")
		}
		if err := displayImageFromReader(errReader{}); err == nil || !strings.Contains(err.Error(), "failed to read image data") {
			t.Errorf("expected read error, got %v", err)
		}
	})
}

func TestIsImageMimeType(t *testing.T) {
	for in, want := range map[string]bool{"image/png": true, "IMAGE/JPEG": true, "image/jpg": true, "image/gif": true, "image/webp": false, "": false} {
		if got := isImageMimeType(in); got != want {
			t.Errorf("isImageMimeType(%q) = %v, want %v", in, got, want)
		}
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestInitConfigReadsConfigFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, key := range []string{"JIRA_CLI_EMAIL", "JIRA_CLI_API_KEY", "JIRA_CLI_ORGANIZATION"} {
		t.Setenv(key, "")
	}
	resetTestViper()
	defer resetTestViper()

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte("email: a@example.com\napi_key: k\norganization: org\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prevCfg := cfgFile
	cfgFile = configPath
	defer func() { cfgFile = prevCfg }()

	initConfig()
	if viper.GetString("organization") != "org" || viper.GetString("email") != "a@example.com" {
		t.Fatalf("expected config file to be loaded, got organization %q", viper.GetString("organization"))
	}
	if err := validateConfiguration(nil, nil); err != nil {
		t.Errorf("unexpected validation error: %v", err)
	}
}

// newNoisyImage returns an image with varied pixels so that it compresses poorly.
func newNoisyImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(1)
	for i := range img.Pix {
		seed = seed*1664525 + 1013904223
		img.Pix[i] = byte(seed >> 24)
	}
	return img
}

func encodePNG(w io.Writer, img image.Image) error {
	return png.Encode(w, img)
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gifBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gif.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestConvertMarkdownToADF_IndentedTopLevelList(t *testing.T) {
	tests := []struct {
		name     string
		markdown string
		want     string
	}{
		{
			name:     "tab-indented bullet list with nested item",
			markdown: "\t- a\n\t- b\n\t\t- c",
			want: `[{"content":[` +
				`{"content":[{"content":[{"text":"a","type":"text"}],"type":"paragraph"}],"type":"listItem"},` +
				`{"content":[{"content":[{"text":"b","type":"text"}],"type":"paragraph"},` +
				`{"content":[{"content":[{"content":[{"text":"c","type":"text"}],"type":"paragraph"}],"type":"listItem"}],"type":"bulletList"}],"type":"listItem"}` +
				`],"type":"bulletList"}]`,
		},
		{
			name:     "tab-indented ordered list",
			markdown: "\t1. one",
			want:     `[{"content":[{"content":[{"content":[{"text":"one","type":"text"}],"type":"paragraph"}],"type":"listItem"}],"type":"orderedList"}]`,
		},
		{
			name:     "space-indented bullet list",
			markdown: "  * star",
			want:     `[{"content":[{"content":[{"content":[{"text":"star","type":"text"}],"type":"paragraph"}],"type":"listItem"}],"type":"bulletList"}]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(convertMarkdownToADF(tt.markdown)["content"])
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(data) != tt.want {
				t.Errorf("got  %s\nwant %s", data, tt.want)
			}
		})
	}
}
