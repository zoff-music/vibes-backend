package internalerror

// ErrEnvironmentFile keeps parser diagnostics available to the caller without
// including potentially sensitive configuration values in startup logs.
type ErrEnvironmentFile struct {
	Path string
	Err  error
}

func (e ErrEnvironmentFile) Error() string {
	return "error reading environment file " + e.Path
}

func (e ErrEnvironmentFile) Unwrap() error {
	return e.Err
}
