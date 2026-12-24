package pilo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	sessionTokenHeader    = "X-Session-Token"
	clientIPHeader        = "X-Client-Ip"
	clientUserAgentHeader = "X-Client-User-Agent"
	requestIDHeader       = "X-Request-Id"
	idempotencyKeyHeader  = "Idempotency-Key"
	jsonContentType       = "application/json"
	// maxResponseBytes bounds what is read of an answer: far above any answer of the API.
	maxResponseBytes = 16 << 20
)

// pathOf fills the route's {placeholders} with the values, in order. A value is escaped, which
// protects every character except the three values a URL treats specially as a whole segment:
// an empty one, "." and "..", which URL normalization would silently turn into another route.
// They are never valid identifiers: refused before any request.
func pathOf(route string, values []string) (string, error) {
	var path strings.Builder
	rest := route
	for _, value := range values {
		open := strings.IndexByte(rest, '{')
		end := strings.IndexByte(rest, '}')
		if open < 0 || end < open {
			return "", fmt.Errorf("pilo: %s: more values than placeholders", route)
		}
		if value == "" || value == "." || value == ".." {
			return "", fmt.Errorf("pilo: %s: invalid %s: an identifier is expected", route, rest[open+1:end])
		}
		path.WriteString(rest[:open])
		path.WriteString(url.PathEscape(value))
		rest = rest[end+1:]
	}
	if strings.IndexByte(rest, '{') >= 0 {
		return "", fmt.Errorf("pilo: %s: fewer values than placeholders", route)
	}
	path.WriteString(rest)
	return path.String(), nil
}

// needsClientIP marks an operation the API refuses without the visitor's address.
const needsClientIP = true

// do sends one request of the runtime API. A 2xx answer is decoded into out (when out is not
// nil and the answer has a body), any other answer becomes an *Error, and no answer at all a
// *TransportError. An operation that requires the visitor's address is refused before any
// request when WithClientIP is missing.
func (c *Client) do(ctx context.Context, method, route string, pathValues []string, query url.Values, body, out any, opts []RequestOption, requiresClientIP bool) error {
	var options requestOptions
	for _, opt := range opts {
		opt(&options)
	}
	if requiresClientIP && options.clientIP == "" {
		return fmt.Errorf("pilo: %s %s: WithClientIP is required: the visitor's IP address", method, route)
	}
	if options.limit != 0 || options.cursor != "" {
		paged := url.Values{}
		for name, values := range query {
			paged[name] = values
		}
		if options.limit != 0 {
			paged.Set("limit", strconv.Itoa(options.limit))
		}
		if options.cursor != "" {
			paged.Set("cursor", options.cursor)
		}
		query = paged
	}

	path, err := pathOf(route, pathValues)
	if err != nil {
		return err
	}
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	var payload io.Reader
	contentType := jsonContentType
	if file, isFile := body.(File); isFile {
		payload = bytes.NewReader(file.Bytes)
		contentType = file.ContentType
	} else if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("pilo: %s %s: encoding the request: %w", method, route, err)
		}
		payload = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		// The cause may quote the URL: only the route is named.
		return &TransportError{Method: method, Route: route, Err: errors.New("invalid request")}
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Accept", jsonContentType)
	if body != nil {
		request.Header.Set("Content-Type", contentType)
	}
	if options.sessionToken != "" {
		request.Header.Set(sessionTokenHeader, options.sessionToken)
	}
	if options.clientIP != "" {
		request.Header.Set(clientIPHeader, options.clientIP)
	}
	if options.clientUA != "" {
		request.Header.Set(clientUserAgentHeader, options.clientUA)
	}
	if options.requestID != "" {
		request.Header.Set(requestIDHeader, options.requestID)
	}
	if options.idempotencyKey != "" {
		request.Header.Set(idempotencyKeyHeader, options.idempotencyKey)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return &TransportError{Method: method, Route: route, Err: withoutURL(err)}
	}
	defer response.Body.Close()
	if options.info != nil {
		*options.info = ResponseInfo{Status: response.StatusCode, RequestID: response.Header.Get(requestIDHeader)}
	}
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return &TransportError{Method: method, Route: route, Err: withoutURL(err)}
	}

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return errorFrom(response, answer, time.Now())
	}
	if out == nil || len(answer) == 0 {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return &TransportError{Method: method, Route: route, Err: errors.New("the answer is not the expected JSON")}
	}
	return nil
}

// withoutURL drops the URL net/http puts in its errors: a path may hold a link's token, and
// an error message must never carry one.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

// File is a file an operation sends as it is, such as an organization's logo.
type File struct {
	// ContentType is its media type, e.g. image/png.
	ContentType string
	Bytes       []byte
}
