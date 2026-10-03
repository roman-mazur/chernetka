package code

// Diagnostic is a problem found on a line of a buffer.
type Diagnostic struct {
	Line     int
	Col      int // the byte offset in the line where the problem starts
	Severity Severity
	Message  string
}

// Severity is how bad a Diagnostic is.
type Severity int

const (
	SeverityError Severity = iota
	SeverityWarning
)
