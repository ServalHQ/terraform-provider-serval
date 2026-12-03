package apiclient

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

type APIError struct {
	StatusCode int
}

func (e APIError) Error() string {
	if e.StatusCode == 0 {
		return "serval API returned no response"
	}
	return fmt.Sprintf("serval API request failed with HTTP status %d", e.StatusCode)
}

func CheckResponse(resp *http.Response) error {
	if resp == nil {
		return &APIError{}
	}
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return nil
	}
	return &APIError{StatusCode: resp.StatusCode}
}

type AuthError struct {
	StatusCode int
	reason     string
	cause      error
}

func (e AuthError) Error() string {
	message := "serval authentication failed"
	if e.reason != "" {
		message += ": " + e.reason
	}
	if e.StatusCode != 0 {
		message += fmt.Sprintf(" (HTTP status %d)", e.StatusCode)
	}
	return message
}

func (e AuthError) Format(state fmt.State, _ rune) {
	_, _ = io.WriteString(state, e.Error())
}

func (e AuthError) Unwrap() error {
	return e.cause
}

func authFailure(reason string, status int, err error) error {
	return &AuthError{StatusCode: status, reason: reason, cause: err}
}

type requestError struct {
	cause error
}

func (e requestError) Error() string {
	var authErr *AuthError
	if errors.As(e.cause, &authErr) {
		return authErr.Error()
	}
	return "serval HTTP request failed"
}

func (e requestError) Format(state fmt.State, _ rune) {
	_, _ = io.WriteString(state, e.Error())
}

func (e requestError) Unwrap() error {
	return e.cause
}

func requestFailure(err error) error {
	if err == nil {
		return nil
	}
	return &requestError{cause: err}
}
