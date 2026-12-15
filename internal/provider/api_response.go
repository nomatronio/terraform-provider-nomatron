package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

const maxAPIResponseBytes = 16 << 20

type apiStatusError struct {
	code   int
	detail string
}

func (e *apiStatusError) Error() string {
	return e.detail
}

func isAPINotFound(err error) bool {
	status, ok := err.(*apiStatusError)
	return ok && status.code == http.StatusNotFound
}

func readAPIResponse(rsp *http.Response, requestErr error, subject string, success ...int) ([]byte, error) {
	if requestErr != nil {
		// The URL in a transport error can contain credentials.
		var urlErr *url.Error
		if errors.As(requestErr, &urlErr) {
			requestErr = urlErr.Err
		}
		return nil, fmt.Errorf("%s: %w", subject, requestErr)
	}
	defer rsp.Body.Close()

	detail := fmt.Sprintf("%s (HTTP %d %s)", subject, rsp.StatusCode, http.StatusText(rsp.StatusCode))
	if rsp.Request != nil && rsp.Request.Response != nil {
		return nil, fmt.Errorf("%s (response followed a redirect)", detail)
	}
	body, err := io.ReadAll(io.LimitReader(rsp.Body, maxAPIResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: could not read response: %s", detail, redactAPIResponse(rsp, err.Error()))
	}
	if len(body) > maxAPIResponseBytes {
		return nil, fmt.Errorf("%s: response exceeds %d bytes", detail, maxAPIResponseBytes)
	}

	if slices.Contains(success, rsp.StatusCode) {
		return body, nil
	}

	message, err := decodeAPIError(rsp, body)
	if err != nil {
		return nil, fmt.Errorf("%s: could not decode error response: %s", detail, redactAPIResponse(rsp, err.Error()))
	}
	if message != "" {
		detail += ": " + redactAPIResponse(rsp, message)
	}
	return nil, &apiStatusError{code: rsp.StatusCode, detail: detail}
}

func decodeAPIError(rsp *http.Response, body []byte) (string, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return "", nil
	}

	contentType := rsp.Header.Get("Content-Type")
	if strings.Contains(contentType, "json") || body[0] == '{' {
		var response struct {
			sdk.ApiResponseError
			Message string          `json:"message"`
			Error   json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(body, &response); err != nil {
			return "", err
		}
		if len(response.Errors) > 0 || response.Meta.Code != "" || response.Meta.Status != "" {
			return formatAPIError(&response.ApiResponseError), nil
		}
		if response.Message != "" {
			return response.Message, nil
		}
		var message string
		_ = json.Unmarshal(response.Error, &message)
		return message, nil
	}

	if strings.HasPrefix(contentType, "text/plain") {
		return string(body), nil
	}
	return "", nil
}

func redactAPIResponse(rsp *http.Response, message string) string {
	if rsp.Request != nil {
		_, token, _ := strings.Cut(rsp.Request.Header.Get("Authorization"), " ")
		if token != "" {
			return strings.ReplaceAll(message, token, "[redacted]")
		}
	}
	return message
}

func readAPIData[T any](rsp *http.Response, requestErr error, subject string) (T, error) {
	var zero T
	body, err := readAPIResponse(rsp, requestErr, subject, http.StatusOK)
	if err != nil {
		return zero, err
	}

	var envelope struct {
		Data *T `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return zero, fmt.Errorf("%s (HTTP %d): could not decode response: %s", subject, rsp.StatusCode, redactAPIResponse(rsp, err.Error()))
	}
	if envelope.Data == nil {
		return zero, fmt.Errorf("%s (HTTP %d): could not decode response: missing data", subject, rsp.StatusCode)
	}
	return *envelope.Data, nil
}

func deleteAPIResource(rsp *http.Response, requestErr error, subject string, success ...int) error {
	body, err := readAPIResponse(rsp, requestErr, subject, success...)
	if isAPINotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(body) > 0 && strings.Contains(rsp.Header.Get("Content-Type"), "json") && !json.Valid(body) {
		return fmt.Errorf("%s (HTTP %d): could not decode response: invalid JSON", subject, rsp.StatusCode)
	}
	return nil
}
