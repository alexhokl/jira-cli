package cmd

import (
	"net/http"
	"strings"
	"testing"
)

func TestRunStartAndCloseSprint(t *testing.T) {
	tests := []struct {
		name      string
		run       func() error
		setID     func(int64)
		wantState string
		wantOut   string
	}{
		{
			name:      "start",
			run:       func() error { return runStartSprint(nil, nil) },
			setID:     func(id int64) { startSprintOpts.id = id },
			wantState: "active",
			wantOut:   "Sprint started",
		},
		{
			name:      "close",
			run:       func() error { return runCloseSprint(nil, nil) },
			setID:     func(id int64) { closeSprintOpts.id = id },
			wantState: "closed",
			wantOut:   "Sprint closed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := useRecordingRouter(t, map[string]mockRoute{
				"POST /rest/agile/1.0/sprint/42": {body: `{}`},
			})
			tt.setID(42)
			defer tt.setID(0)

			out, err := captureStdout(t, tt.run)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(out, tt.wantOut) {
				t.Errorf("expected output %q, got %q", tt.wantOut, out)
			}
			req, ok := rr.find(http.MethodPost, "/rest/agile/1.0/sprint/42")
			if !ok {
				t.Fatal("expected POST to sprint endpoint")
			}
			if got := req.jsonBody(t)["state"]; got != tt.wantState {
				t.Errorf("expected state %q, got %v", tt.wantState, got)
			}
		})
	}
}

func TestRunStartSprint_APIError(t *testing.T) {
	useRecordingRouter(t, map[string]mockRoute{
		"POST /rest/agile/1.0/sprint/7": {status: http.StatusBadRequest, body: `{"errorMessages":["cannot start"]}`},
	})
	startSprintOpts.id = 7
	defer func() { startSprintOpts.id = 0 }()

	_, err := captureStdout(t, func() error { return runStartSprint(nil, nil) })
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "cannot start") {
		t.Errorf("expected error body in error, got %v", err)
	}
}

func TestRunCreateSprint(t *testing.T) {
	t.Run("with dates", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/agile/1.0/sprint": {status: http.StatusCreated, body: `{"id":1}`},
		})
		createSprintOpts = createSprintOptions{boardId: 5, name: "Sprint 1", start: "2024-01-01", end: "2024-01-14"}
		defer func() { createSprintOpts = createSprintOptions{} }()

		out, err := captureStdout(t, func() error { return runCreateSprint(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Sprint created") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPost, "/rest/agile/1.0/sprint")
		body := req.jsonBody(t)
		if body["name"] != "Sprint 1" {
			t.Errorf("expected name, got %v", body["name"])
		}
		if body["originBoardId"] != float64(5) {
			t.Errorf("expected originBoardId 5, got %v", body["originBoardId"])
		}
		if s, _ := body["startDate"].(string); !strings.HasPrefix(s, "2024-01-01T") {
			t.Errorf("expected startDate, got %v", body["startDate"])
		}
		if s, _ := body["endDate"].(string); !strings.HasPrefix(s, "2024-01-14T") {
			t.Errorf("expected endDate, got %v", body["endDate"])
		}
	})

	invalid := []struct {
		name    string
		opts    createSprintOptions
		wantErr string
	}{
		{"invalid start", createSprintOptions{boardId: 1, name: "x", start: "bad"}, "invalid start date"},
		{"invalid end", createSprintOptions{boardId: 1, name: "x", end: "2024-13-01"}, "invalid end date"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			rr := useRecordingRouter(t, nil)
			createSprintOpts = tt.opts
			defer func() { createSprintOpts = createSprintOptions{} }()

			err := runCreateSprint(nil, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}
			if len(rr.requests) != 0 {
				t.Errorf("expected no requests, got %d", len(rr.requests))
			}
		})
	}

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		createSprintOpts = createSprintOptions{boardId: 1, name: "x"}
		defer func() { createSprintOpts = createSprintOptions{} }()
		if err := runCreateSprint(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRunUpdateSprint(t *testing.T) {
	t.Run("no fields", func(t *testing.T) {
		updateSprintOpts = updateSprintOptions{id: 1}
		defer func() { updateSprintOpts = updateSprintOptions{} }()
		err := runUpdateSprint(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "at least one of") {
			t.Fatalf("expected validation error, got %v", err)
		}
	})

	t.Run("invalid dates", func(t *testing.T) {
		for _, opts := range []updateSprintOptions{
			{id: 1, start: "nope"},
			{id: 1, end: "nope"},
		} {
			updateSprintOpts = opts
			if err := runUpdateSprint(nil, nil); err == nil || !strings.Contains(err.Error(), "invalid") {
				t.Errorf("expected invalid date error for %+v, got %v", opts, err)
			}
		}
		updateSprintOpts = updateSprintOptions{}
	})

	t.Run("success", func(t *testing.T) {
		rr := useRecordingRouter(t, map[string]mockRoute{
			"POST /rest/agile/1.0/sprint/9": {body: `{}`},
		})
		updateSprintOpts = updateSprintOptions{id: 9, name: "Renamed", start: "2024-02-01", end: "2024-02-14"}
		defer func() { updateSprintOpts = updateSprintOptions{} }()

		out, err := captureStdout(t, func() error { return runUpdateSprint(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Sprint updated") {
			t.Errorf("unexpected output %q", out)
		}
		req, _ := rr.find(http.MethodPost, "/rest/agile/1.0/sprint/9")
		body := req.jsonBody(t)
		if body["name"] != "Renamed" {
			t.Errorf("expected name Renamed, got %v", body["name"])
		}
		if _, ok := body["state"]; ok {
			t.Errorf("did not expect state in body: %v", body)
		}
		if body["startDate"] == nil || body["endDate"] == nil {
			t.Errorf("expected dates in body: %v", body)
		}
	})

	t.Run("api error", func(t *testing.T) {
		useRecordingRouter(t, nil)
		updateSprintOpts = updateSprintOptions{id: 9, name: "x"}
		defer func() { updateSprintOpts = updateSprintOptions{} }()
		if err := runUpdateSprint(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRunGetSprint(t *testing.T) {
	sprintJSON := `{"id":42,"name":"Sprint 42","state":"active","originBoardId":3,` +
		`"startDate":"2024-01-01T00:00:00.000Z","endDate":"2024-01-14T00:00:00.000Z",` +
		`"completeDate":"2024-01-15T00:00:00.000Z","goal":"Ship it"}`

	t.Run("text", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/agile/1.0/sprint/42": {body: sprintJSON},
		})
		getSprintOpts = getSprintOptions{id: 42, format: "text"}
		defer func() { getSprintOpts = getSprintOptions{} }()

		out, err := captureStdout(t, func() error { return runGetSprint(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"ID: 42", "Name: Sprint 42", "State: active", "Board ID: 3", "Start Date:", "End Date:", "Complete Date:", "Goal: Ship it"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("text minimal closed", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/agile/1.0/sprint/1": {body: `{"id":1,"name":"Old","state":"closed"}`},
		})
		getSprintOpts = getSprintOptions{id: 1, format: "text"}
		defer func() { getSprintOpts = getSprintOptions{} }()

		out, err := captureStdout(t, func() error { return runGetSprint(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "State: closed") || strings.Contains(out, "Goal:") || strings.Contains(out, "Board ID:") {
			t.Errorf("unexpected output:\n%s", out)
		}
	})

	t.Run("json", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/agile/1.0/sprint/42": {body: sprintJSON},
		})
		getSprintOpts = getSprintOptions{id: 42, format: "json"}
		defer func() { getSprintOpts = getSprintOptions{} }()

		out, err := captureStdout(t, func() error { return runGetSprint(nil, nil) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, `"name": "Sprint 42"`) {
			t.Errorf("expected JSON output, got:\n%s", out)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		useRecordingRouter(t, map[string]mockRoute{
			"GET /rest/agile/1.0/sprint/42": {body: `not json`},
		})
		getSprintOpts = getSprintOptions{id: 42}
		defer func() { getSprintOpts = getSprintOptions{} }()
		err := runGetSprint(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to parse") {
			t.Fatalf("expected parse error, got %v", err)
		}
	})

	t.Run("not found", func(t *testing.T) {
		useRecordingRouter(t, nil)
		getSprintOpts = getSprintOptions{id: 42}
		defer func() { getSprintOpts = getSprintOptions{} }()
		if err := runGetSprint(nil, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRunDeleteBoard(t *testing.T) {
	rr := useRecordingRouter(t, map[string]mockRoute{
		"DELETE /rest/agile/1.0/board/12": {status: http.StatusNoContent},
	})
	deleteBoardOpts.boardId = 12
	defer func() { deleteBoardOpts.boardId = 0 }()

	out, err := captureStdout(t, func() error { return runDeleteBoard(nil, nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Board 12 has been deleted") {
		t.Errorf("unexpected output %q", out)
	}
	if rr.count(http.MethodDelete, "/rest/agile/1.0/board/12") != 1 {
		t.Error("expected one DELETE request")
	}

	deleteBoardOpts.boardId = 13
	if err := runDeleteBoard(nil, nil); err == nil {
		t.Error("expected error for unknown board")
	}
}
