package server

import (
	"context"
	"errors"

	"gatekeep/internal/db"
)

// maxCallID is the largest integer JavaScript holds exactly. Past it, the UI
// could show one request and approve another.
const maxCallID = 1<<53 - 1

var errCallID = errors.New("no request id is available")

// openRequest is a request whose agent is still waiting for an answer.
type openRequest struct {
	call   db.ToolCall // the copy that is shown and run
	answer chan db.ToolCall
	result *heldResult // set after See Results
}

// heldResult is what a command returned, before the user agreed to send it.
// It is never written to the database or to a file.
type heldResult struct {
	status string
	text   string
	limit  int // the output limit when the result arrived
}

func (r heldResult) truncated() bool {
	return r.status == db.ExecutionOK && overLimit(r.text, r.limit)
}

func (s *Server) queueCall(ctx context.Context, call db.ToolCall) (openRequest, error) {
	s.requestsMu.Lock()
	defer s.requestsMu.Unlock()
	// SQLite reuses the id of a deleted last row. An id is used once per process,
	// so a card that is still on screen can never approve a later request.
	stored, err := s.store.MaxToolCallID(ctx)
	if err != nil {
		return openRequest{}, err
	}
	last := max(stored, s.lastCallID)
	if last >= maxCallID {
		return openRequest{}, errCallID
	}
	call.ID = last + 1
	created, err := s.store.CreateToolCall(ctx, call)
	if err != nil {
		return openRequest{}, err
	}
	request := openRequest{call: created, answer: make(chan db.ToolCall, 1)}
	s.lastCallID = created.ID
	s.requests[created.ID] = request
	return request, nil
}

func (s *Server) dropCall(id int64) {
	s.requestsMu.Lock()
	delete(s.requests, id)
	s.requestsMu.Unlock()
}

func (s *Server) trustedCall(call db.ToolCall) (db.ToolCall, bool) {
	s.requestsMu.Lock()
	request, ok := s.requests[call.ID]
	s.requestsMu.Unlock()
	if !ok {
		return call, false
	}
	call = withRequest(call, request.call)
	if call.Status == db.ToolCallReview {
		call.Result = nil
		call.Output = nil
		if request.result != nil {
			call.ExecutionStatus = &request.result.status
			call.Result = &request.result.text
		}
	}
	return call, true
}

func (s *Server) setHeldResult(id int64, result *heldResult) {
	s.requestsMu.Lock()
	defer s.requestsMu.Unlock()
	if request, ok := s.requests[id]; ok {
		request.result = result
		s.requests[id] = request
	}
}

func (s *Server) heldResult(id int64) (heldResult, bool) {
	s.requestsMu.Lock()
	defer s.requestsMu.Unlock()
	request, ok := s.requests[id]
	if !ok || request.result == nil {
		return heldResult{}, false
	}
	return *request.result, true
}

// withRequest returns call asking for exactly what request asked for.
func withRequest(call, request db.ToolCall) db.ToolCall {
	call.ResourceID = request.ResourceID
	call.ResourceName = request.ResourceName
	call.ResourceType = request.ResourceType
	call.HarnessName = request.HarnessName
	call.Command = request.Command
	call.Reason = request.Reason
	return call
}

func openCall(call db.ToolCall) bool {
	return call.Status == db.ToolCallPending || call.Status == db.ToolCallExecuting || call.Status == db.ToolCallReview
}
