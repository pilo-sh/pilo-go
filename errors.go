package pilo

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// unknownErrorCode is the code of an answer that is not Pilo's error envelope (a proxy's page,
// an empty body).
const unknownErrorCode = "UNKNOWN_ERROR"

// Error is a refusal or a failure answered by Pilo. Decide on Status and Code, which are
// stable; Message is text for a person and may change.
//
//	var apiErr *pilo.Error
//	if errors.As(err, &apiErr) && apiErr.Code == "INVALID_CREDENTIALS" { … }
type Error struct {
	// Status is the HTTP status of the answer.
	Status int
	// Code is stable and machine-readable (INVALID_CREDENTIALS, RATE_LIMITED…).
	Code string
	// Message is human-readable.
	Message string
	// RequestID correlates the request: quote it when asking about a failure.
	RequestID string
	// Details is machine-readable context (fields, remainingAttempts…), when Pilo gives one.
	Details map[string]any
	// RetryAfter is how long to wait before trying again, when Pilo says so (429); zero otherwise.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	text := fmt.Sprintf("pilo: %d %s: %s", e.Status, e.Code, e.Message)
	if e.RequestID != "" {
		text += " (request " + e.RequestID + ")"
	}
	return text
}

// IsCode reports whether err is, or wraps, an answer of Pilo with that code.
func IsCode(err error, code string) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}

// TransportError is a request that got no usable answer from Pilo (DNS, connection, TLS,
// timeout, a body that is not what was announced). Nothing says whether Pilo received the
// request: retry only what is safe to repeat. It names the route, never its values.
type TransportError struct {
	Method string
	// Route is the operation's path as the contract writes it, placeholders included.
	Route string
	Err   error
}

func (e *TransportError) Error() string {
	return fmt.Sprintf("pilo: %s %s: %v", e.Method, e.Route, e.Err)
}

// Unwrap gives the cause: errors.Is(err, context.DeadlineExceeded) works through it.
func (e *TransportError) Unwrap() error {
	return e.Err
}

// errorFrom builds the error from whatever Pilo, or something in front of it, answered.
func errorFrom(response *http.Response, body []byte, now time.Time) *Error {
	var envelope struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		RequestID string         `json:"requestId"`
		Details   map[string]any `json:"details"`
	}
	// A body that is not the envelope leaves it empty: the fallbacks below apply.
	_ = json.Unmarshal(body, &envelope)

	apiErr := &Error{
		Status:    response.StatusCode,
		Code:      envelope.Code,
		Message:   envelope.Message,
		RequestID: envelope.RequestID,
		Details:   envelope.Details,
	}
	if apiErr.Code == "" {
		apiErr.Code = unknownErrorCode
	}
	if apiErr.Message == "" {
		apiErr.Message = fmt.Sprintf("Pilo answered %d", response.StatusCode)
	}
	if apiErr.RequestID == "" {
		apiErr.RequestID = response.Header.Get(requestIDHeader)
	}
	if wait, ok := retryAfter(response.Header.Get("Retry-After"), now); ok {
		apiErr.RetryAfter = wait
	} else if seconds, ok := envelope.Details["retryAfter"].(float64); ok && seconds > 0 {
		apiErr.RetryAfter = time.Duration(seconds * float64(time.Second))
	}
	return apiErr
}

// retryAfter reads a Retry-After header: a number of seconds, or an HTTP date.
func retryAfter(header string, now time.Time) (time.Duration, bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, false
	}
	if seconds, err := strconv.ParseFloat(header, 64); err == nil {
		if seconds < 0 {
			seconds = 0
		}
		return time.Duration(seconds * float64(time.Second)), true
	}
	if date, err := http.ParseTime(header); err == nil {
		if wait := date.Sub(now); wait > 0 {
			return wait, true
		}
		return 0, true
	}
	return 0, false
}
