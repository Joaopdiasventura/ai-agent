package handlers

import "ai-agent/internal/agent"

type AskRequest struct {
	Content string `json:"content"`
}

type AskResponse struct {
	Response    string           `json:"response"`
	HasResponse bool             `json:"has_response"`
	Evidence    []agent.Evidence `json:"evidence,omitempty"`
	Error       string           `json:"error,omitempty"`
}
