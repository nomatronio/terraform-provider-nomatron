package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

const (
	maxAPIResponseBytes = 8 << 20
	maxAPIErrorExcerpt  = 1 << 10
	apiNotFoundCode     = "NOT_FOUND"
)

var errAPINotFound = errors.New("API resource not found")

// errCompleteListMiss means a fully decoded list did not include the resource.
var errCompleteListMiss = errors.New("not in the complete list")

func isAPINotFound(err error) bool {
	return errors.Is(err, errAPINotFound)
}

func isCompleteListMiss(err error) bool {
	return errors.Is(err, errCompleteListMiss)
}

func readAPIData[T any](target string, rsp *http.Response, requestErr error) (T, error) {
	return readAPIDataStatus[T](target, rsp, requestErr, http.StatusOK)
}

func readAPIDataStatus[T any](target string, rsp *http.Response, requestErr error, status int) (T, error) {
	var result T
	body, err := readAPIResponse(target, rsp, requestErr, status)
	if err != nil {
		return result, err
	}

	var envelope struct {
		Data *T `json:"data"`
	}
	if !isJSONResponse(rsp) {
		return result, fmt.Errorf("%s: HTTP %d: expected a JSON response, got Content-Type %q", target, rsp.StatusCode, redactAPIResponse(rsp, rsp.Header.Get("Content-Type")))
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return result, fmt.Errorf("%s: HTTP %d: decode response: %s", target, rsp.StatusCode, redactAPIResponse(rsp, err.Error()))
	}
	if envelope.Data == nil {
		return result, fmt.Errorf("%s: HTTP %d: response is missing data", target, rsp.StatusCode)
	}
	return *envelope.Data, nil
}

func deleteAPIResource(target string, rsp *http.Response, requestErr error, successStatuses ...int) error {
	body, err := readAPIResponse(target, rsp, requestErr, successStatuses...)
	if isAPINotFound(err) {
		return nil
	}
	if err == nil && rsp.StatusCode != http.StatusNoContent && isJSONResponse(rsp) && !json.Valid(body) {
		return fmt.Errorf("%s: HTTP %d: invalid JSON response", target, rsp.StatusCode)
	}
	return err
}

func readAPIResponse(target string, rsp *http.Response, requestErr error, successStatuses ...int) ([]byte, error) {
	if requestErr != nil {
		var urlErr *url.Error
		if errors.As(requestErr, &urlErr) {
			// Omit the request URL, which may contain authentication data.
			requestErr = urlErr.Err
			// net/http includes the complete Location header in this error.
			if strings.HasPrefix(requestErr.Error(), "failed to parse Location header") {
				requestErr = errors.New("invalid redirect location")
			}
		}
		return nil, fmt.Errorf("%s: request failed: %s", target, requestErr)
	}
	defer func() { _ = rsp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(rsp.Body, maxAPIResponseBytes+1))
	if err != nil {
		detail := redactAPIResponse(rsp, err.Error())
		if rsp.StatusCode == http.StatusNotFound {
			detail += ", " + apiResponseExcerpt(rsp, body)
		}
		return nil, fmt.Errorf("%s: HTTP %d: read response: %s", target, rsp.StatusCode, detail)
	}
	if err := checkAPIResponse(target, rsp, body, successStatuses...); err != nil {
		return nil, err
	}
	return body, nil
}

func checkAPIResponse(target string, rsp *http.Response, body []byte, successStatuses ...int) error {
	// net/http sets Request.Response on every request made while following redirects.
	redirected := rsp.Request != nil && rsp.Request.Response != nil
	if len(body) > maxAPIResponseBytes || redirected {
		reason := "response exceeds size limit"
		if redirected {
			reason = "request was redirected"
		}
		if rsp.StatusCode >= http.StatusBadRequest {
			reason += ", " + apiResponseExcerpt(rsp, body)
		}
		return fmt.Errorf("%s: HTTP %d: %s", target, rsp.StatusCode, reason)
	}
	if slices.Contains(successStatuses, rsp.StatusCode) {
		return nil
	}

	var envelope sdk.ApiResponseError
	jsonError := isJSONResponse(rsp) && json.Unmarshal(body, &envelope) == nil
	if rsp.StatusCode == http.StatusNotFound {
		if rsp.Request != nil && jsonError && (envelope.Meta.Code == apiNotFoundCode ||
			(len(envelope.Errors) > 0 && envelope.Errors[0].Code == apiNotFoundCode)) {
			return fmt.Errorf("%s: HTTP %d: %w: %s", target, rsp.StatusCode, errAPINotFound, redactAPIResponse(rsp, formatAPIError(&envelope)))
		}
		return fmt.Errorf("%s: HTTP %d: unconfirmed API not-found response, %s", target, rsp.StatusCode, apiResponseExcerpt(rsp, body))
	}
	if jsonError && (len(envelope.Errors) > 0 || envelope.Meta.Code != "") {
		return fmt.Errorf("%s: HTTP %d: %s", target, rsp.StatusCode, redactAPIResponse(rsp, formatAPIError(&envelope)))
	}
	return fmt.Errorf("%s: HTTP %d: %s", target, rsp.StatusCode, apiResponseExcerpt(rsp, body))
}

func isJSONResponse(rsp *http.Response) bool {
	mediaType, _, err := mime.ParseMediaType(rsp.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

func apiResponseExcerpt(rsp *http.Response, body []byte) string {
	contentType := redactAPIResponse(rsp, rsp.Header.Get("Content-Type"))
	excerpt := strings.TrimSpace(redactAPIResponse(rsp, string(body)))
	if len(excerpt) > maxAPIErrorExcerpt {
		excerpt = excerpt[:maxAPIErrorExcerpt] + "..."
	}
	return fmt.Sprintf("Content-Type %q, response body %q", contentType, excerpt)
}

func redactAPIResponse(rsp *http.Response, text string) string {
	for req := rsp.Request; req != nil; req = req.Response.Request {
		if token, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer "); ok && token != "" {
			encoded, _ := json.Marshal(token)
			text = strings.NewReplacer(token, "[redacted]", string(encoded[1:len(encoded)-1]), "[redacted]").Replace(text)
		}
		if req.Response == nil {
			break
		}
	}
	return text
}
