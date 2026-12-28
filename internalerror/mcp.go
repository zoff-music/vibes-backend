package internalerror

// ErrMCPInput exposes only locally authored instructions to the agent.
// The optional cause may contain private input and must stay internal.
type ErrMCPInput struct {
	Message string
	Err     error `json:"-"`
}

func (e ErrMCPInput) Error() string {
	return "error validating MCP input: " + e.Message
}

func (e ErrMCPInput) Unwrap() error {
	return e.Err
}
