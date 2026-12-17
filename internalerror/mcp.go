package internalerror

// ErrMCPInput contains only locally authored instructions safe for an agent.
type ErrMCPInput struct {
	Message string
}

func (e ErrMCPInput) Error() string {
	return "error validating MCP input: " + e.Message
}
