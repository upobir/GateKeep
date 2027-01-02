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
	return withRequest(call, request.call), true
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
