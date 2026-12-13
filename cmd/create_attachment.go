package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/alexhokl/jira-cli/swagger"
)

type createAttachmentOptions struct {
	id     string
	files  []string
	format string
}

var createAttachmentOpts = createAttachmentOptions{}

var createAttachmentCmd = &cobra.Command{
	Use:   "attachment",
	Short: "Upload files as attachments to an issue",
	Example: `  # Attach a file to an issue
  jira-cli create attachment -i PROJ-123 -f report.csv

  # Attach several files in one request
  jira-cli create attachment -i PROJ-123 -f a.csv -f b.csv

  # Print the created attachments as JSON
  jira-cli create attachment -i PROJ-123 -f a.csv --format json`,
	RunE: runCreateAttachment,
}

func init() {
	createCmd.AddCommand(createAttachmentCmd)

	flags := createAttachmentCmd.Flags()
	flags.StringVarP(&createAttachmentOpts.id, "id", "i", "", "Issue ID")
	flags.StringSliceVarP(&createAttachmentOpts.files, "file", "f", nil, "Path of a file to attach (repeatable)")
	flags.StringVar(&createAttachmentOpts.format, "format", "table", "Output format: table or json")

	_ = createAttachmentCmd.MarkFlagRequired("id")
	_ = createAttachmentCmd.MarkFlagRequired("file")
}

func runCreateAttachment(_ *cobra.Command, _ []string) error {
	if createAttachmentOpts.format != "table" && createAttachmentOpts.format != "json" {
		return fmt.Errorf("invalid format %q: must be table or json", createAttachmentOpts.format)
	}

	attachments, err := uploadAttachments(
		getConfiguration().Servers[0].URL,
		viper.GetString("email"),
		viper.GetString("api_key"),
		createAttachmentOpts.id,
		createAttachmentOpts.files,
	)
	if err != nil {
		return err
	}

	if createAttachmentOpts.format == "json" {
		return printJSON(attachments)
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tFILENAME\tSIZE")
	for _, a := range attachments {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%d\n", a.GetId(), a.GetFilename(), a.GetSize())
	}
	return w.Flush()
}

// uploadAttachments uploads the files at paths to an issue in a single
// multipart request. The generated client cannot be used here as its
// AddAttachment has no file parameter and does not send the
// X-Atlassian-Token header required by Jira.
func uploadAttachments(serverURL, email, apiKey, issueKey string, paths []string) ([]swagger.Attachment, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one file must be specified")
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("cannot read file %s: %w", p, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", p)
		}
	}

	// Stream the multipart body so large files are not held in memory.
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		pw.CloseWithError(writeAttachmentParts(mw, paths))
	}()

	endpoint := fmt.Sprintf("%s/rest/api/3/issue/%s/attachments", strings.TrimRight(serverURL, "/"), url.PathEscape(issueKey))
	req, err := http.NewRequest(http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.SetBasicAuth(email, apiKey)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Atlassian-Token", "no-check")

	resp, err := getConfiguration().HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to upload attachments: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s\n\n%s", resp.Status, string(body))
	}

	var attachments []swagger.Attachment
	if err := json.Unmarshal(body, &attachments); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return attachments, nil
}

// writeAttachmentParts writes one "file" part per path and closes the writer.
func writeAttachmentParts(mw *multipart.Writer, paths []string) error {
	for _, p := range paths {
		if err := writeAttachmentPart(mw, p); err != nil {
			return err
		}
	}
	return mw.Close()
}

func writeAttachmentPart(mw *multipart.Writer, path string) error {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	name := filepath.Base(path)
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": name}))
	h.Set("Content-Type", contentType)

	part, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, f)
	return err
}
