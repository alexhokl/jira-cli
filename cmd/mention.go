package cmd

import (
	"fmt"
	"regexp"
	"strings"
)

// Mentions are written in markdown as @[Display Name]. Before conversion to
// ADF, resolveMentions looks each name up and rewrites it to
// @[Display Name](accountid:<id>), which parseInlineMarkdown turns into an
// ADF mention node. The resolved form can also be written by hand, e.g. when
// a display name is shared by more than one user.

// mentionTokenPattern matches @[Name] with an optional (accountid:<id>).
var mentionTokenPattern = regexp.MustCompile(`@\[([^\[\]\n]+)\](\(accountid:[^)\s]+\))?`)

// resolvedMentionPattern matches a resolved mention @[Name](accountid:<id>).
var resolvedMentionPattern = regexp.MustCompile(`@\[([^\[\]\n]+)\]\(accountid:([^)\s]+)\)`)

// mentionCandidate is a user a mention name may refer to.
type mentionCandidate struct {
	accountID   string
	displayName string
}

// lookupUsersByName returns the active Atlassian users matching name. It is a
// variable so that tests can replace it.
var lookupUsersByName = func(name string) ([]mentionCandidate, error) {
	client := newClient()
	users, _, err := client.UserSearchAPI.FindUsers(getAuthContext()).Query(name).MaxResults(50).Execute()
	if err != nil {
		return nil, fmt.Errorf("failed to search users for mention %q: %w", name, wrapAPIError(err))
	}
	var candidates []mentionCandidate
	for _, user := range users {
		if !user.GetActive() || user.GetAccountType() != "atlassian" {
			continue
		}
		candidates = append(candidates, mentionCandidate{
			accountID:   user.GetAccountId(),
			displayName: user.GetDisplayName(),
		})
	}
	return candidates, nil
}

// resolveMentions rewrites every unresolved @[Name] in markdown to
// @[Name](accountid:<id>). Names are matched exactly (case ignored) against
// display names; a name with no match or more than one match is an error.
// Mentions inside fenced code blocks and inline code are left alone.
func resolveMentions(markdown string) (string, error) {
	if !strings.Contains(markdown, "@[") {
		return markdown, nil
	}

	cache := map[string]string{}
	resolve := func(name string) (string, error) {
		key := strings.ToLower(strings.TrimSpace(name))
		if id, ok := cache[key]; ok {
			return id, nil
		}
		candidates, err := lookupUsersByName(strings.TrimSpace(name))
		if err != nil {
			return "", err
		}
		var matches []mentionCandidate
		for _, c := range candidates {
			if strings.EqualFold(strings.TrimSpace(c.displayName), strings.TrimSpace(name)) {
				matches = append(matches, c)
			}
		}
		switch len(matches) {
		case 1:
			cache[key] = matches[0].accountID
			return matches[0].accountID, nil
		case 0:
			var names []string
			for _, c := range candidates {
				names = append(names, c.displayName)
			}
			if len(names) == 0 {
				return "", fmt.Errorf("mention @[%s]: no user found", name)
			}
			return "", fmt.Errorf("mention @[%s]: no user with that exact display name; similar: %s", name, strings.Join(names, ", "))
		default:
			var ids []string
			for _, m := range matches {
				ids = append(ids, m.accountID)
			}
			return "", fmt.Errorf("mention @[%s]: %d users share this name; write @[%s](accountid:<id>) with one of: %s", name, len(matches), name, strings.Join(ids, ", "))
		}
	}

	lines := strings.Split(markdown, "\n")
	inFence := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence || !strings.Contains(line, "@[") {
			continue
		}
		resolved, err := resolveMentionsInLine(line, resolve)
		if err != nil {
			return "", err
		}
		lines[i] = resolved
	}
	return strings.Join(lines, "\n"), nil
}

// resolveMentionsInLine resolves the mentions of one line, skipping inline
// code spans.
func resolveMentionsInLine(line string, resolve func(string) (string, error)) (string, error) {
	var result strings.Builder
	remaining := line
	for remaining != "" {
		codeStart, codeEnd := findCodeSpan(remaining)
		segment := remaining
		if codeStart != -1 {
			segment = remaining[:codeStart]
		}

		var resolveErr error
		replaced := mentionTokenPattern.ReplaceAllStringFunc(segment, func(token string) string {
			if resolveErr != nil {
				return token
			}
			parts := mentionTokenPattern.FindStringSubmatch(token)
			if parts[2] != "" {
				return token
			}
			id, err := resolve(parts[1])
			if err != nil {
				resolveErr = err
				return token
			}
			return fmt.Sprintf("@[%s](accountid:%s)", parts[1], id)
		})
		if resolveErr != nil {
			return "", resolveErr
		}
		result.WriteString(replaced)

		if codeStart == -1 {
			break
		}
		result.WriteString(remaining[codeStart:codeEnd])
		remaining = remaining[codeEnd:]
	}
	return result.String(), nil
}

// convertMarkdownToADFWithMentions resolves the mentions of markdown and
// converts it to ADF.
func convertMarkdownToADFWithMentions(markdown string) (map[string]any, error) {
	resolved, err := resolveMentions(markdown)
	if err != nil {
		return nil, err
	}
	return convertMarkdownToADF(resolved), nil
}

// findMention returns the start and end (exclusive) of the first resolved
// mention @[Name](accountid:<id>) in text, with its name and account ID, or
// -1 values if there is none.
func findMention(text string) (int, int, string, string) {
	loc := resolvedMentionPattern.FindStringSubmatchIndex(text)
	if loc == nil {
		return -1, -1, "", ""
	}
	return loc[0], loc[1], text[loc[2]:loc[3]], text[loc[4]:loc[5]]
}

// newMentionNode returns an ADF mention node.
func newMentionNode(name, accountID string) map[string]any {
	return map[string]any{
		"type": "mention",
		"attrs": map[string]any{
			"id":   accountID,
			"text": "@" + name,
		},
	}
}

// convertADFToEditableMarkdown converts ADF to markdown like
// convertADFToMarkdown, but writes mentions as @[Name](accountid:<id>) so that
// converting the edited markdown back keeps them.
func convertADFToEditableMarkdown(adf any) string {
	return convertADFToMarkdown(replaceMentionNodes(adf))
}

// replaceMentionNodes returns a copy of an ADF tree in which mention nodes are
// replaced by text nodes holding their resolved markdown form.
func replaceMentionNodes(node any) any {
	switch n := node.(type) {
	case map[string]any:
		if n["type"] == "mention" {
			attrs, _ := n["attrs"].(map[string]any)
			id, _ := attrs["id"].(string)
			text, _ := attrs["text"].(string)
			name := strings.TrimPrefix(text, "@")
			if id != "" && name != "" {
				return map[string]any{
					"type": "text",
					"text": fmt.Sprintf("@[%s](accountid:%s)", name, id),
				}
			}
			return n
		}
		copied := make(map[string]any, len(n))
		for k, v := range n {
			copied[k] = replaceMentionNodes(v)
		}
		return copied
	case []any:
		copied := make([]any, len(n))
		for i, v := range n {
			copied[i] = replaceMentionNodes(v)
		}
		return copied
	default:
		return node
	}
}
