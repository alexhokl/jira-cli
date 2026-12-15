package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/alexhokl/helper/cli"
	"github.com/alexhokl/jira-cli/swagger"
	"github.com/alexhokl/jira-cli/swagger_software"
	"github.com/spf13/viper"
)

// timeFixTransport is a custom HTTP transport that fixes Jira's timestamp format
// by adding a colon to timezone offsets (e.g., +0800 -> +08:00)
type timeFixTransport struct {
	transport http.RoundTripper
}

// timezoneRegex matches timezone offsets without colons (e.g., +0800, -0530)
var timezoneRegex = regexp.MustCompile(`(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?)([\+\-])(\d{2})(\d{2})`)

func (t *timeFixTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	transport := t.transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	// Only process JSON responses
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "application/json") {
		return resp, nil
	}

	// Read the response body
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}

	// Fix timezone format: +0800 -> +08:00
	fixedBody := timezoneRegex.ReplaceAll(body, []byte("${1}${2}${3}:${4}"))

	// Replace the response body with the fixed content
	resp.Body = io.NopCloser(bytes.NewReader(fixedBody))
	resp.ContentLength = int64(len(fixedBody))

	return resp, nil
}

func getAuthContext() context.Context {
	email := viper.GetString("email")
	apiKey := viper.GetString("api_key")

	auth := swagger.BasicAuth{
		UserName: email,
		Password: apiKey,
	}

	ctx := context.WithValue(context.Background(), swagger.ContextBasicAuth, auth)
	return ctx
}

// overrideServerURL, when set, points API clients at an alternative server
// (used by tests to route requests to a mock server)
var overrideServerURL string

func getConfiguration() *swagger.Configuration {
	configuration := swagger.NewConfiguration()
	if overrideServerURL != "" {
		configuration.Servers[0].URL = overrideServerURL
	} else {
		configuration.Servers[0].URL = fmt.Sprintf("https://%s.atlassian.net", viper.GetString("organization"))
	}
	configuration.HTTPClient = &http.Client{
		Transport: &timeFixTransport{},
	}
	return configuration
}

func newClient() *swagger.APIClient {
	return swagger.NewAPIClient(getConfiguration())
}

func getSoftwareAuthContext() context.Context {
	email := viper.GetString("email")
	apiKey := viper.GetString("api_key")

	auth := swagger_software.BasicAuth{
		UserName: email,
		Password: apiKey,
	}

	ctx := context.WithValue(context.Background(), swagger_software.ContextBasicAuth, auth)
	return ctx
}

func getSoftwareConfiguration() *swagger_software.Configuration {
	configuration := swagger_software.NewConfiguration()
	if overrideServerURL != "" {
		configuration.Servers[0].URL = overrideServerURL
	} else {
		configuration.Servers[0].URL = fmt.Sprintf("https://%s.atlassian.net", viper.GetString("organization"))
	}
	configuration.HTTPClient = &http.Client{
		Transport: &timeFixTransport{},
	}
	return configuration
}

func newSoftwareClient() *swagger_software.APIClient {
	return swagger_software.NewAPIClient(getSoftwareConfiguration())
}

func getMessageFromEditor() (string, error) {
	if _, err := cli.ResolveEditor(os.Getenv(cli.EditorEnvironmentVariable)); err != nil {
		return "", err
	}

	tmpFile, err := os.CreateTemp("", "jira-comment-*.txt")
	if err != nil {
		return "", fmt.Errorf("failed to create temporary file: %w", err)
	}
	tmpFileName := tmpFile.Name()
	defer func() { _ = os.Remove(tmpFileName) }()
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("failed to close temporary file: %w", err)
	}

	if err := cli.EditFile(tmpFileName); err != nil {
		return "", fmt.Errorf("failed to run editor: %w", err)
	}

	content, err := os.ReadFile(filepath.Clean(tmpFileName))
	if err != nil {
		return "", fmt.Errorf("failed to read temporary file: %w", err)
	}

	return strings.TrimSpace(string(content)), nil
}

// ansiRegex matches ANSI escape sequences
var ansiRegex = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripAnsi removes ANSI escape sequences from a string
func stripAnsi(s string) string {
	return ansiRegex.ReplaceAllString(s, "")
}

// tableWriter provides ANSI-aware tabular output
// It calculates column widths ignoring ANSI escape codes
type tableWriter struct {
	out      io.Writer
	rows     [][]string
	minWidth int
	padding  int
	padChar  byte
}

// newTableWriter creates a new tableWriter
// minWidth is the minimum column width, padding is the space between columns
func newTableWriter(out io.Writer, minWidth, padding int) *tableWriter {
	return &tableWriter{
		out:      out,
		rows:     make([][]string, 0),
		minWidth: minWidth,
		padding:  padding,
		padChar:  ' ',
	}
}

// row adds a row of cells to the table
func (t *tableWriter) row(cells ...string) {
	t.rows = append(t.rows, cells)
}

// flush calculates column widths and writes the formatted table
func (t *tableWriter) flush() {
	if len(t.rows) == 0 {
		return
	}

	// Calculate max visible width for each column
	maxCols := 0
	for _, row := range t.rows {
		if len(row) > maxCols {
			maxCols = len(row)
		}
	}

	colWidths := make([]int, maxCols)
	for _, row := range t.rows {
		for i, cell := range row {
			// Calculate visible width (without ANSI codes)
			visibleWidth := utf8.RuneCountInString(stripAnsi(cell))
			if visibleWidth > colWidths[i] {
				colWidths[i] = visibleWidth
			}
		}
	}

	// Apply minimum width
	for i := range colWidths {
		if colWidths[i] < t.minWidth {
			colWidths[i] = t.minWidth
		}
	}

	// Write rows with proper padding
	for _, row := range t.rows {
		for i, cell := range row {
			_, _ = fmt.Fprint(t.out, cell)

			// Add padding (except for last column)
			if i < len(row)-1 {
				visibleWidth := utf8.RuneCountInString(stripAnsi(cell))
				padding := colWidths[i] - visibleWidth + t.padding
				for j := 0; j < padding; j++ {
					_, _ = fmt.Fprint(t.out, string(t.padChar))
				}
			}
		}
		_, _ = fmt.Fprintln(t.out)
	}
}

// legacyTabWriter returns a standard tabwriter for cases where ANSI codes aren't used
// This is kept for backward compatibility
func legacyTabWriter() *tabwriter.Writer {
	return tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
}

// normalizeUserValue converts user-friendly aliases to their API equivalents.
// Specifically, it converts "me" to "currentUser()" for use in JQL queries.
func normalizeUserValue(value string) string {
	if value == "me" {
		return "currentUser()"
	}
	return value
}

// resolveUserAlias resolves user aliases like "me" to actual account IDs.
// If the value is "me", it fetches and returns the current user's account ID.
// Otherwise, it returns the original value unchanged.
func resolveUserAlias(value string) (string, error) {
	if value != "me" {
		return value, nil
	}

	client := newClient()
	ctx := getAuthContext()

	currentUser, _, err := client.MyselfAPI.GetCurrentUser(ctx).Execute()
	if err != nil {
		return "", fmt.Errorf("failed to get current user: %w", err)
	}

	return currentUser.GetAccountId(), nil
}

// wrapAPIError wraps an API error with detailed error body if available.
// This works with both swagger.GenericOpenAPIError and swagger_software.GenericOpenAPIError.
func wrapAPIError(err error) error {
	if err == nil {
		return nil
	}

	// Try swagger.GenericOpenAPIError
	var swaggerErr *swagger.GenericOpenAPIError
	if errors.As(err, &swaggerErr) {
		body := string(swaggerErr.Body())
		if body != "" {
			return fmt.Errorf("%s\n\n%s", err, body)
		}
	}

	// Try swagger_software.GenericOpenAPIError
	var softwareErr *swagger_software.GenericOpenAPIError
	if errors.As(err, &softwareErr) {
		body := string(softwareErr.Body())
		if body != "" {
			return fmt.Errorf("%s\n\n%s", err, body)
		}
	}

	return err
}

// sprintInfo holds basic information about a sprint
type sprintInfo struct {
	id   int
	name string
}

// lookupSprintByName searches for a sprint by name in the boards associated with a project.
// It returns the sprint ID if found, or an error if not found or if multiple matches exist.
func lookupSprintByName(projectKey string, sprintName string) (int, error) {
	client := newSoftwareClient()
	ctx := getSoftwareAuthContext()

	// Find boards for the project
	boards, err := getBoardsForProject(client, ctx, projectKey)
	if err != nil {
		return 0, fmt.Errorf("failed to find boards for project %s: %w", projectKey, err)
	}

	if len(boards) == 0 {
		return 0, fmt.Errorf("no boards found for project %s; use sprint ID instead (run 'jira-cli list sprints --board-id <id>')", projectKey)
	}

	// Search for the sprint in all boards
	var matchingSprints []sprintInfo

	for _, board := range boards {
		boardId := board.GetId()

		sprints, err := getSprintsForBoard(client, ctx, boardId)
		if err != nil {
			// Skip boards that fail (may not have sprints enabled)
			continue
		}

		for _, sprint := range sprints {
			if strings.EqualFold(sprint.GetName(), sprintName) {
				matchingSprints = append(matchingSprints, sprintInfo{
					id:   int(sprint.GetId()),
					name: sprint.GetName(),
				})
			}
		}
	}

	if len(matchingSprints) == 0 {
		return 0, fmt.Errorf("sprint %q not found in project %s; use 'jira-cli list sprints --board-id <id>' to find available sprints", sprintName, projectKey)
	}

	if len(matchingSprints) > 1 {
		// Check if all matches are the same sprint ID (same sprint on multiple boards)
		firstId := matchingSprints[0].id
		allSame := true
		for _, s := range matchingSprints[1:] {
			if s.id != firstId {
				allSame = false
				break
			}
		}
		if !allSame {
			return 0, fmt.Errorf("multiple sprints named %q found; use sprint ID instead", sprintName)
		}
	}

	return matchingSprints[0].id, nil
}

// getBoardsForProject retrieves all boards associated with a project
func getBoardsForProject(client *swagger_software.APIClient, ctx context.Context, projectKey string) ([]swagger_software.GetAllBoards200ResponseValuesInner, error) {
	var allBoards []swagger_software.GetAllBoards200ResponseValuesInner
	var startAt int64 = 0

	for {
		result, _, err := client.BoardAPI.GetAllBoards(ctx).
			ProjectKeyOrId(projectKey).
			StartAt(startAt).
			Execute()
		if err != nil {
			return nil, err
		}

		allBoards = append(allBoards, result.GetValues()...)

		if result.GetIsLast() {
			break
		}

		startAt = result.GetStartAt() + int64(result.GetMaxResults())
	}

	return allBoards, nil
}

// getSprintsForBoard retrieves all sprints for a board
func getSprintsForBoard(client *swagger_software.APIClient, ctx context.Context, boardId int64) ([]swagger_software.SprintBean, error) {
	var allSprints []swagger_software.SprintBean
	var startAt int64 = 0

	for {
		resp, err := client.BoardAPI.GetAllSprints(ctx, boardId).StartAt(startAt).Execute()
		if err != nil {
			return nil, err
		}

		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to read response body: %w", err)
		}

		var result sprintsResponse
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("failed to parse response: %w", err)
		}

		allSprints = append(allSprints, result.Values...)

		if result.IsLast {
			break
		}

		startAt = int64(result.StartAt + result.MaxResults)
	}

	return allSprints, nil
}

// newADFDocument creates an Atlassian Document Format (ADF) document from plain text.
// ADF is the format used by Jira Cloud for rich text fields like description and comments.
func newADFDocument(text string) map[string]any {
	return map[string]any{
		"type":    "doc",
		"version": 1,
		"content": []map[string]any{
			{
				"type": "paragraph",
				"content": []map[string]any{
					{
						"type": "text",
						"text": text,
					},
				},
			},
		},
	}
}

// convertMarkdownToADF converts markdown text to Atlassian Document Format (ADF).
// This preserves markdown formatting like headings, lists, code blocks, etc.
func convertMarkdownToADF(markdown string) map[string]any {
	lines := strings.Split(markdown, "\n")
	var content []map[string]any

	i := 0
	for i < len(lines) {
		line := lines[i]

		// Skip empty lines
		if strings.TrimSpace(line) == "" {
			i++
			continue
		}

		// Check for code block
		if strings.HasPrefix(line, "```") {
			language := strings.TrimPrefix(line, "```")
			var codeLines []string
			i++
			for i < len(lines) && !strings.HasPrefix(lines[i], "```") {
				codeLines = append(codeLines, lines[i])
				i++
			}
			i++ // skip closing ```

			codeBlock := map[string]any{
				"type": "codeBlock",
				"content": []map[string]any{
					{
						"type": "text",
						"text": strings.Join(codeLines, "\n"),
					},
				},
			}
			if language != "" {
				codeBlock["attrs"] = map[string]any{
					"language": language,
				}
			}
			content = append(content, codeBlock)
			continue
		}

		// Check for heading
		if strings.HasPrefix(line, "#") {
			level := 0
			for _, c := range line {
				if c == '#' {
					level++
				} else {
					break
				}
			}
			if level > 0 && level <= 6 {
				text := strings.TrimSpace(strings.TrimLeft(line, "#"))
				content = append(content, map[string]any{
					"type": "heading",
					"attrs": map[string]any{
						"level": level,
					},
					"content": parseInlineMarkdown(text),
				})
				i++
				continue
			}
		}

		// Check for horizontal rule
		if line == "---" || line == "***" || line == "___" {
			content = append(content, map[string]any{
				"type": "rule",
			})
			i++
			continue
		}

		// Check for blockquote
		if strings.HasPrefix(line, "> ") {
			var quoteContent []map[string]any
			for i < len(lines) && strings.HasPrefix(lines[i], "> ") {
				quoteLine := strings.TrimPrefix(lines[i], "> ")
				quoteContent = append(quoteContent, map[string]any{
					"type":    "paragraph",
					"content": parseInlineMarkdown(quoteLine),
				})
				i++
			}
			content = append(content, map[string]any{
				"type":    "blockquote",
				"content": quoteContent,
			})
			continue
		}

		// Check for unordered list (the first item may be indented)
		listLine := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(listLine, "- ") || strings.HasPrefix(listLine, "* ") {
			listItems, newIndex := parseList(lines, i, false)
			content = append(content, map[string]any{
				"type":    "bulletList",
				"content": listItems,
			})
			i = newIndex
			continue
		}

		// Check for ordered list
		if isOrderedListItem(listLine) {
			listItems, newIndex := parseList(lines, i, true)
			content = append(content, map[string]any{
				"type":    "orderedList",
				"content": listItems,
			})
			i = newIndex
			continue
		}

		// Check for table
		if strings.HasPrefix(line, "|") && strings.HasSuffix(strings.TrimSpace(line), "|") {
			tableRows, newIndex := parseTable(lines, i)
			if len(tableRows) > 0 {
				content = append(content, map[string]any{
					"type":    "table",
					"attrs":   map[string]any{"isNumberColumnEnabled": false, "layout": "default"},
					"content": tableRows,
				})
			}
			i = newIndex
			continue
		}

		// Check for expand block
		if strings.HasPrefix(line, ":::expand") {
			title := strings.TrimSpace(strings.TrimPrefix(line, ":::expand"))
			var innerContent []map[string]any
			innerContent, i = collectFencedBlock(lines, i)
			content = append(content, map[string]any{
				"type":    "expand",
				"attrs":   map[string]any{"title": title},
				"content": innerContent,
			})
			continue
		}

		// Check for panel block (:::info, :::note, :::warning, :::success, :::error)
		if panelType, title, ok := parsePanelOpening(line); ok {
			var innerContent []map[string]any
			innerContent, i = collectFencedBlock(lines, i)
			if title != "" {
				titleParagraph := map[string]any{
					"type": "paragraph",
					"content": []map[string]any{
						{
							"type":  "text",
							"text":  title,
							"marks": []map[string]any{{"type": "strong"}},
						},
					},
				}
				innerContent = append([]map[string]any{titleParagraph}, innerContent...)
			}
			content = append(content, map[string]any{
				"type":    "panel",
				"attrs":   map[string]any{"panelType": panelType},
				"content": innerContent,
			})
			continue
		}

		// Regular paragraph
		content = append(content, map[string]any{
			"type":    "paragraph",
			"content": parseInlineMarkdown(line),
		})
		i++
	}

	return map[string]any{
		"type":    "doc",
		"version": 1,
		"content": content,
	}
}

// panelTypes lists the ADF panel types that can be written as a :::<type> block.
var panelTypes = []string{"info", "note", "warning", "success", "error"}

// parsePanelOpening reports whether line opens a panel block (":::info Title"),
// returning the panel type and the optional title.
func parsePanelOpening(line string) (panelType string, title string, ok bool) {
	if !strings.HasPrefix(line, ":::") {
		return "", "", false
	}
	rest := strings.TrimPrefix(line, ":::")
	for _, pt := range panelTypes {
		if rest == pt {
			return pt, "", true
		}
		if strings.HasPrefix(rest, pt+" ") {
			return pt, strings.TrimSpace(strings.TrimPrefix(rest, pt)), true
		}
	}
	return "", "", false
}

// collectFencedBlock converts the lines after the opening line at index start up to
// the closing ":::" (or the end of input) into ADF block nodes, and returns them
// with the index of the line after the block.
func collectFencedBlock(lines []string, start int) ([]map[string]any, int) {
	var bodyLines []string
	i := start + 1
	for i < len(lines) && lines[i] != ":::" {
		bodyLines = append(bodyLines, lines[i])
		i++
	}
	if i < len(lines) {
		i++ // skip closing :::
	}

	innerDoc := convertMarkdownToADF(strings.Join(bodyLines, "\n"))
	innerContent, _ := innerDoc["content"].([]map[string]any)
	return innerContent, i
}

// parseInlineMarkdown parses inline markdown formatting (bold, italic, code, links, etc.)
// Resolved mentions, inline code and links are handled in the order they appear, whichever comes
// first; the text between them is parsed for bold, italic and strikethrough.
func parseInlineMarkdown(text string) []map[string]any {
	if text == "" {
		return nil
	}

	var result []map[string]any
	remaining := text

	for len(remaining) > 0 {
		codeStart, codeEnd := findCodeSpan(remaining)
		linkStart, linkEnd, linkText, linkURL := findLink(remaining)
		mentionStart, mentionEnd, mentionName, mentionID := findMention(remaining)

		switch {
		case mentionStart != -1 && (codeStart == -1 || mentionStart < codeStart) && (linkStart == -1 || mentionStart < linkStart):
			result = append(result, parseFormattedText(remaining[:mentionStart])...)
			result = append(result, newMentionNode(mentionName, mentionID))
			remaining = remaining[mentionEnd:]
		case codeStart != -1 && (linkStart == -1 || codeStart < linkStart):
			result = append(result, parseFormattedText(remaining[:codeStart])...)
			result = append(result, map[string]any{
				"type": "text",
				"text": remaining[codeStart+1 : codeEnd-1],
				"marks": []map[string]any{
					{"type": "code"},
				},
			})
			remaining = remaining[codeEnd:]
		case linkStart != -1:
			result = append(result, parseFormattedText(remaining[:linkStart])...)
			result = append(result, map[string]any{
				"type": "text",
				"text": linkText,
				"marks": []map[string]any{
					{
						"type": "link",
						"attrs": map[string]any{
							"href": linkURL,
						},
					},
				},
			})
			remaining = remaining[linkEnd:]
		default:
			result = append(result, parseFormattedText(remaining)...)
			remaining = ""
		}
	}

	return result
}

// findCodeSpan returns the start and end (exclusive) of the first inline code
// span `code` in text, or -1, -1 if there is none. Two backticks with nothing
// between them are not code, as ADF text nodes cannot be empty.
func findCodeSpan(text string) (int, int) {
	start := strings.Index(text, "`")
	if start == -1 {
		return -1, -1
	}
	length := strings.Index(text[start+1:], "`")
	if length <= 0 {
		return -1, -1
	}
	return start, start + 1 + length + 1
}

// findLink returns the start and end (exclusive) of the first link
// [text](url) in text, with its text and URL, or -1 values if there is none.
// A "[" that does not start a link is skipped, and parentheses inside the URL
// are kept when they are balanced.
func findLink(text string) (int, int, string, string) {
	offset := 0
	for {
		open := strings.Index(text[offset:], "[")
		if open == -1 {
			return -1, -1, "", ""
		}
		open += offset

		closeBracket := strings.IndexAny(text[open+1:], "[]")
		if closeBracket == -1 {
			return -1, -1, "", ""
		}
		closeBracket += open + 1
		if text[closeBracket] == '[' {
			// Nested "[": the link, if any, starts there.
			offset = closeBracket
			continue
		}

		linkText := text[open+1 : closeBracket]
		if closeBracket+1 >= len(text) || text[closeBracket+1] != '(' || linkText == "" {
			offset = closeBracket + 1
			continue
		}

		urlStart := closeBracket + 2
		urlEnd := findClosingParen(text, urlStart)
		if urlEnd == -1 || urlEnd == urlStart {
			offset = closeBracket + 1
			continue
		}
		return open, urlEnd + 1, linkText, text[urlStart:urlEnd]
	}
}

// findClosingParen returns the index of the ")" that closes a "(" just before
// start, skipping balanced pairs, or -1 if it is not closed.
func findClosingParen(text string, start int) int {
	depth := 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// parseFormattedText parses bold, italic and strikethrough formatting,
// handling whichever starts first.
func parseFormattedText(text string) []map[string]any {
	if text == "" {
		return nil
	}

	var result []map[string]any
	remaining := text

	for len(remaining) > 0 {
		start, end, inner, mark := findEmphasis(remaining)
		if start == -1 {
			result = append(result, map[string]any{
				"type": "text",
				"text": remaining,
			})
			break
		}
		if start > 0 {
			result = append(result, map[string]any{
				"type": "text",
				"text": remaining[:start],
			})
		}
		result = append(result, map[string]any{
			"type": "text",
			"text": inner,
			"marks": []map[string]any{
				{"type": mark},
			},
		})
		remaining = remaining[end:]
	}

	return result
}

// findEmphasis returns the start and end (exclusive) of the first **bold**,
// *italic* or ~~strikethrough~~ in text, with its inner text and ADF mark
// type, or -1 values if there is none. As in CommonMark, the inner text may
// not start or end with a space, so "a * b * c" stays plain text.
func findEmphasis(text string) (int, int, string, string) {
	for i := 0; i < len(text); i++ {
		switch {
		case strings.HasPrefix(text[i:], "**"):
			if end, inner, ok := matchDelimited(text, i, "**"); ok {
				return i, end, inner, "strong"
			}
		case strings.HasPrefix(text[i:], "~~"):
			if end, inner, ok := matchDelimited(text, i, "~~"); ok {
				return i, end, inner, "strike"
			}
		case text[i] == '*':
			if end, inner, ok := matchDelimited(text, i, "*"); ok && (end >= len(text) || text[end] != '*') {
				return i, end, inner, "em"
			}
		}
	}
	return -1, -1, "", ""
}

// matchDelimited matches delim at start with the next delim after it, and
// returns the end (exclusive) of the closing delim and the text between them.
func matchDelimited(text string, start int, delim string) (int, string, bool) {
	innerStart := start + len(delim)
	length := strings.Index(text[innerStart:], delim)
	if length <= 0 {
		return 0, "", false
	}
	inner := text[innerStart : innerStart+length]
	if strings.TrimSpace(inner[:1]) == "" || strings.TrimSpace(inner[len(inner)-1:]) == "" {
		return 0, "", false
	}
	return innerStart + length + len(delim), inner, true
}

// isOrderedListItem checks if a line is an ordered list item (e.g., "1. text")
func isOrderedListItem(line string) bool {
	for i, c := range line {
		if c >= '0' && c <= '9' {
			continue
		}
		if c == '.' && i > 0 && i+1 < len(line) && line[i+1] == ' ' {
			return true
		}
		break
	}
	return false
}

// getListIndent returns the indentation level of a list item
func getListIndent(line string) int {
	indent := 0
	for _, c := range line {
		switch c {
		case ' ':
			indent++
		case '\t':
			indent += 2
		default:
			return indent / 2
		}
	}
	return indent / 2
}

// parseList parses a list (bullet or ordered) and returns list items
func parseList(lines []string, startIndex int, ordered bool) ([]map[string]any, int) {
	var items []map[string]any
	i := startIndex
	baseIndent := getListIndent(lines[i])

	for i < len(lines) {
		line := lines[i]
		trimmedLine := strings.TrimSpace(line)

		// Empty line ends the list
		if trimmedLine == "" {
			break
		}

		currentIndent := getListIndent(line)

		// If we're back to a lower indent, we're done with this list level
		if currentIndent < baseIndent {
			break
		}

		// Check if this is a list item at our level
		isUnordered := strings.HasPrefix(trimmedLine, "- ") || strings.HasPrefix(trimmedLine, "* ")
		isOrdered := isOrderedListItem(trimmedLine)

		if currentIndent == baseIndent && (isUnordered || isOrdered) {
			// Extract the text after the list marker
			var itemText string
			if isUnordered {
				if strings.HasPrefix(trimmedLine, "- ") {
					itemText = strings.TrimPrefix(trimmedLine, "- ")
				} else {
					itemText = strings.TrimPrefix(trimmedLine, "* ")
				}
			} else {
				// Remove "N. " prefix
				dotIdx := strings.Index(trimmedLine, ". ")
				if dotIdx != -1 {
					itemText = trimmedLine[dotIdx+2:]
				}
			}

			itemContent := []map[string]any{
				{
					"type":    "paragraph",
					"content": parseInlineMarkdown(itemText),
				},
			}

			// Check for nested list
			i++
			if i < len(lines) {
				nextIndent := getListIndent(lines[i])
				nextTrimmed := strings.TrimSpace(lines[i])
				nextIsUnordered := strings.HasPrefix(nextTrimmed, "- ") || strings.HasPrefix(nextTrimmed, "* ")
				nextIsOrdered := isOrderedListItem(nextTrimmed)

				if nextIndent > baseIndent && (nextIsUnordered || nextIsOrdered) {
					nestedItems, newIndex := parseList(lines, i, nextIsOrdered)
					if nextIsOrdered {
						itemContent = append(itemContent, map[string]any{
							"type":    "orderedList",
							"content": nestedItems,
						})
					} else {
						itemContent = append(itemContent, map[string]any{
							"type":    "bulletList",
							"content": nestedItems,
						})
					}
					i = newIndex
				}
			}

			items = append(items, map[string]any{
				"type":    "listItem",
				"content": itemContent,
			})
		} else {
			break
		}
	}

	return items, i
}

// parseTable parses a markdown table and returns table rows
func parseTable(lines []string, startIndex int) ([]map[string]any, int) {
	var rows []map[string]any
	i := startIndex

	for i < len(lines) {
		line := strings.TrimSpace(lines[i])

		// Check if this is still a table row
		if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
			break
		}

		// Skip separator row (|---|---|)
		if strings.Contains(line, "---") {
			i++
			continue
		}

		// Parse cells
		cells := strings.Split(line, "|")
		var cellContent []map[string]any

		for _, cell := range cells {
			cell = strings.TrimSpace(cell)
			if cell == "" {
				continue
			}

			cellContent = append(cellContent, map[string]any{
				"type": "tableCell",
				"attrs": map[string]any{
					"colspan": 1,
					"rowspan": 1,
				},
				"content": []map[string]any{
					{
						"type":    "paragraph",
						"content": parseInlineMarkdown(cell),
					},
				},
			})
		}

		if len(cellContent) > 0 {
			rows = append(rows, map[string]any{
				"type":    "tableRow",
				"content": cellContent,
			})
		}

		i++
	}

	return rows, i
}

// extractProjectKeyFromIssueKey extracts the project key from an issue key.
// For example, "PROJ-123" returns "PROJ", "MYPROJECT-456" returns "MYPROJECT".
// If no dash is found, the entire issue key is returned.
func extractProjectKeyFromIssueKey(issueKey string) string {
	if idx := strings.LastIndex(issueKey, "-"); idx != -1 {
		return issueKey[:idx]
	}
	return issueKey
}

// filterBoardsByType filters boards by the specified type.
// This is a workaround for the swagger-generated code which incorrectly serializes
// the type parameter as type[type]=value instead of type=value.
func filterBoardsByType(boards []swagger_software.GetAllBoards200ResponseValuesInner, boardType string) []swagger_software.GetAllBoards200ResponseValuesInner {
	var filtered []swagger_software.GetAllBoards200ResponseValuesInner
	for _, board := range boards {
		if board.GetType() == boardType {
			filtered = append(filtered, board)
		}
	}
	return filtered
}

// openBrowser opens the specified URL in the default browser.
// It uses platform-specific commands: open on macOS, xdg-open on Linux, and rundll32 url.dll,FileProtocolHandler on Windows
// (not "cmd /c start", where cmd.exe treats & in a URL as a command separator).
func openBrowser(url string) error {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url) // #nosec G204 -- fixed opener binary; url is a single argument, no shell
	case "linux":
		cmd = exec.Command("xdg-open", url) // #nosec G204 -- fixed opener binary; url is a single argument, no shell
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url) // #nosec G204 -- fixed opener binary; url is a single argument, no shell
	default:
		return fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}

	return cmd.Start()
}

// printJSON marshals v to indented JSON and writes it to stdout.
func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// getIssueURL returns the URL to view an issue in the browser.
func getIssueURL(issueKey string) string {
	return fmt.Sprintf("https://%s.atlassian.net/browse/%s", viper.GetString("organization"), issueKey)
}
