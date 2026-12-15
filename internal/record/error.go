// Package record parses and checks the rows of the rlp-app export format, as the device API receives them.
package record

const (
	CodeBadJSON        = "bad_json"
	CodeInvalid        = "invalid"
	CodeUnknownField   = "unknown_field"
	CodeImmutable      = "immutable"
	CodeConsentRefused = "consent_refused"
)

// Error is a refused row. Its message never contains a submitted value.
type Error struct {
	Code    string
	Field   string
	Message string
}

func (e *Error) Error() string {
	return e.Message
}

func invalid(field, message string) *Error {
	return &Error{Code: CodeInvalid, Field: field, Message: message}
}
