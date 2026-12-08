package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"unicode/utf8"

	"gatekeep/internal/db"
	"gatekeep/internal/mcp"
)

const (
	outputLimitKey     = "output_character_limit"
	defaultOutputLimit = 20_000
)

func (s *Server) outputLimit(ctx context.Context) int {
	if s.store == nil {
		return defaultOutputLimit
	}
	setting, err := s.store.GetSetting(ctx, outputLimitKey)
	if err != nil {
		return defaultOutputLimit
	}
	limit, err := strconv.Atoi(setting.Value)
	if err != nil || limit < 0 {
		return defaultOutputLimit
	}
	return limit
}

func (s *Server) handleGetOutputLimit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]int{"characters": s.outputLimit(r.Context())})
}

func (s *Server) handlePutOutputLimit(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	var body struct {
		Characters *int `json:"characters"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Characters == nil || *body.Characters < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "characters must be a non-negative integer; 0 means unlimited"})
		return
	}
	if _, err := s.store.PutSetting(r.Context(), outputLimitKey, strconv.Itoa(*body.Characters)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save the output limit"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"characters": *body.Characters})
}

// prepareOutput fixes the delivery format when a successful result is ready.
// Review and MCP delivery reuse the persisted path, even if settings change.
func (s *Server) prepareOutput(call db.ToolCall) db.ToolCallOutput {
	if s.store == nil || call.Result == nil || call.ExecutionStatus == nil || *call.ExecutionStatus != db.ExecutionOK ||
		(call.Status != db.ToolCallReview && call.Status != db.ToolCallApproved) {
		return db.ToolCallOutput{}
	}
	if call.Output != nil {
		return *call.Output
	}
	ctx := context.Background()
	output := db.ToolCallOutput{}
	limit := s.outputLimit(ctx)
	raw := *call.Result
	if limit > 0 {
		count := utf8.RuneCountInString(raw)
		if count > limit {
			if path, err := saveOutput(os.TempDir(), call.ID, raw); err == nil {
				previewEnd := len(raw)
				previewChars := min(limit, 500)
				seen := 0
				for index := range raw {
					if seen == previewChars {
						previewEnd = index
						break
					}
					seen++
				}
				output = db.ToolCallOutput{FilePath: path, Preview: raw[:previewEnd], TotalCharacters: count}
			}
		}
	}
	return output
}

// clientOutcome changes delivery only. History and result review keep the full result.
func (s *Server) clientOutcome(call db.ToolCall, outcome mcp.Outcome) mcp.Outcome {
	if !outcome.OK {
		return outcome
	}
	output := call.Output
	if output == nil || output.FilePath == "" {
		return outcome
	}
	outcome.Result = nil
	outcome.Truncated = true
	outcome.FilePath = output.FilePath
	outcome.Preview = output.Preview
	outcome.TotalCharacters = output.TotalCharacters
	return outcome
}

// saveOutput writes only the serialized plugin result, never the MCP envelope.
// Files remain available until the user or operating system removes them.
func saveOutput(tempDir string, callID int64, raw string) (string, error) {
	dir := filepath.Join(tempDir, "gatekeep", "outputs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("output location is not a directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, strconv.FormatInt(callID, 10)+"_*.json")
	if err != nil {
		return "", err
	}
	path := file.Name()
	_, writeErr := file.WriteString(raw)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return "", writeErr
		}
		return "", closeErr
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return absolute, nil
}
