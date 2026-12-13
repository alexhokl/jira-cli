package cmd

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestUploadAttachments(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"report.csv": "a,b\n1,2\n",
		"notes.txt":  "hello",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name      string
		paths     []string
		status    int
		response  string
		wantErr   string
		wantCalls int32
		wantIDs   []string
	}{
		{
			name:      "single file",
			paths:     []string{filepath.Join(dir, "report.csv")},
			status:    http.StatusOK,
			response:  `[{"id":"101","filename":"report.csv","size":8,"created":"2026-12-05T08:00:00.000+0800"}]`,
			wantCalls: 1,
			wantIDs:   []string{"101"},
		},
		{
			name:      "multiple files",
			paths:     []string{filepath.Join(dir, "report.csv"), filepath.Join(dir, "notes.txt")},
			status:    http.StatusOK,
			response:  `[{"id":"101","filename":"report.csv","size":8},{"id":"102","filename":"notes.txt","size":5}]`,
			wantCalls: 1,
			wantIDs:   []string{"101", "102"},
		},
		{
			name:      "missing file is rejected before any request",
			paths:     []string{filepath.Join(dir, "report.csv"), filepath.Join(dir, "missing.csv")},
			wantErr:   "missing.csv",
			wantCalls: 0,
		},
		{
			name:      "directory is rejected",
			paths:     []string{dir},
			wantErr:   "not a regular file",
			wantCalls: 0,
		},
		{
			name:      "error response body is returned",
			paths:     []string{filepath.Join(dir, "notes.txt")},
			status:    http.StatusForbidden,
			response:  `{"errorMessages":["You do not have permission to create attachments for this issue."]}`,
			wantErr:   "do not have permission",
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls int32
			server := newMockServer(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&calls, 1)
				if r.Method != http.MethodPost {
					t.Errorf("method = %s, want POST", r.Method)
				}
				if r.URL.Path != "/rest/api/3/issue/PROJ-1/attachments" {
					t.Errorf("path = %s", r.URL.Path)
				}
				if got := r.Header.Get("X-Atlassian-Token"); got != "no-check" {
					t.Errorf("X-Atlassian-Token = %q", got)
				}
				if user, pass, ok := r.BasicAuth(); !ok || user != "test@example.com" || pass != "test-api-key" {
					t.Errorf("basic auth = %q/%q/%v", user, pass, ok)
				}
				mr, err := r.MultipartReader()
				if err != nil {
					t.Fatalf("multipart reader: %v", err)
				}
				var got []string
				for {
					part, err := mr.NextPart()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatalf("next part: %v", err)
					}
					if part.FormName() != "file" {
						t.Errorf("form name = %q, want file", part.FormName())
					}
					data, _ := io.ReadAll(part)
					if want := files[part.FileName()]; string(data) != want {
						t.Errorf("content of %s = %q, want %q", part.FileName(), data, want)
					}
					got = append(got, part.FileName())
				}
				if len(got) != len(tt.paths) {
					t.Errorf("parts = %v, want %d", got, len(tt.paths))
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.response))
			})
			defer server.Close()

			attachments, err := uploadAttachments(server.URL, "test@example.com", "test-api-key", "PROJ-1", tt.paths)

			if got := atomic.LoadInt32(&calls); got != tt.wantCalls {
				t.Errorf("calls = %d, want %d", got, tt.wantCalls)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(attachments) != len(tt.wantIDs) {
				t.Fatalf("got %d attachments, want %d", len(attachments), len(tt.wantIDs))
			}
			for i, id := range tt.wantIDs {
				if attachments[i].GetId() != id {
					t.Errorf("attachment %d id = %s, want %s", i, attachments[i].GetId(), id)
				}
			}
		})
	}
}

func TestUploadAttachmentsNoFiles(t *testing.T) {
	if _, err := uploadAttachments("http://unused", "u", "p", "PROJ-1", nil); err == nil {
		t.Fatal("expected error for no files")
	}
}
