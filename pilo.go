// Package pilo is the Go SDK of the Pilo runtime API: what an application's backend calls with
// an API key (sk_…), acting for a signed-in person by passing their session token.
//
//	client, err := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))
//	if err != nil {
//		return err
//	}
//	signedIn, err := client.Auth.SignIn(ctx, pilo.AuthSignInParams{Email: email, Password: password},
//		pilo.WithClientIP(visitorIP))
//	if err != nil {
//		return err
//	}
//	organizations, err := client.Organizations.List(ctx, pilo.WithSessionToken(signedIn.Session.Token))
//
// Operations are grouped in services (client.Auth, client.Organizations…), one method per
// operation of the API's OpenAPI contract, from which models_gen.go and services_gen.go are
// generated. A refusal of the API is an *Error, usable with errors.As; a request that got no
// answer is a *TransportError. The admin and operator APIs are not covered.
//
// The package imports the standard library only.
package pilo

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithHTTPClient replaces http.DefaultClient: timeouts, transport, instrumentation.
func WithHTTPClient(httpClient *http.Client) ClientOption {
	return func(c *Client) {
		if httpClient != nil {
			c.httpClient = httpClient
		}
	}
}

// NewClient returns a client of the instance at baseURL (for example
// "https://api.example.com"), authenticated by a runtime API key (sk_…). The key is a secret:
// this SDK is meant for a backend.
func NewClient(baseURL, apiKey string, opts ...ClientOption) (*Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, errors.New("pilo: baseURL must be an absolute http(s) URL")
	}
	if apiKey == "" {
		return nil, errors.New("pilo: apiKey is required")
	}
	c := &Client{
		baseURL:    strings.TrimRight(parsed.String(), "/"),
		apiKey:     apiKey,
		httpClient: http.DefaultClient,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.bindServices()
	return c, nil
}

type requestOptions struct {
	sessionToken   string
	clientIP       string
	clientUA       string
	requestID      string
	idempotencyKey string
	limit          int
	cursor         string
	info           *ResponseInfo
}

// RequestOption accompanies one call.
type RequestOption func(*requestOptions)

// WithSessionToken makes the call act for the signed-in person whose session token this is
// (sent in x-session-token).
func WithSessionToken(token string) RequestOption {
	return func(o *requestOptions) { o.sessionToken = token }
}

// WithClientIP gives the visitor's IP address (sent in x-client-ip): Pilo rate-limits on it,
// and trusts it because the request carries a valid API key.
func WithClientIP(ip string) RequestOption {
	return func(o *requestOptions) { o.clientIP = ip }
}

// WithClientUserAgent gives the visitor's user agent (sent in x-client-user-agent) on the calls
// that open a session: the person sees it as the session's browser and system
// (Account.ListSessions).
func WithClientUserAgent(userAgent string) RequestOption {
	return func(o *requestOptions) { o.clientUA = userAgent }
}

// WithRequestID sends a correlation id of yours (x-request-id): Pilo returns it in its answers,
// errors included (WithResponseInfo, Error.RequestID), and writes it in its logs. Letters, digits, ".", "_" and "-", 128 characters at most; anything
// else is replaced by an id Pilo generates.
func WithRequestID(id string) RequestOption {
	return func(o *requestOptions) { o.requestID = id }
}

// WithLimit asks a list for pages of that many items, from 1 to 100. Pilo answers 100 by
// default.
func WithLimit(limit int) RequestOption {
	return func(o *requestOptions) { o.limit = limit }
}

// WithCursor asks a list for the page after a cursor: the NextCursor of the previous page.
func WithCursor(cursor string) RequestOption {
	return func(o *requestOptions) { o.cursor = cursor }
}

// WithIdempotencyKey sends the idempotency key of a create that may be retried in the
// Idempotency-Key header: the same as the field of the params that carries it (the ID of a usage
// event, the IdempotencyKey of a credit reservation), which may then be left nil.
func WithIdempotencyKey(key string) RequestOption {
	return func(o *requestOptions) { o.idempotencyKey = key }
}

// ResponseInfo is what an answer of Pilo says beside its body.
type ResponseInfo struct {
	// Status is the HTTP status of the answer.
	Status int
	// RequestID correlates the request (x-request-id): yours when you sent one.
	RequestID string
}

// Created reports whether a create that may be replayed did create (201) rather than answer a
// previous call (200).
func (r ResponseInfo) Created() bool {
	return r.Status == http.StatusCreated
}

// WithResponseInfo fills info with the status and the request id of the answer, on success as
// on an error answered by Pilo.
//
//	var info pilo.ResponseInfo
//	event, err := client.Usage.ReportEvent(ctx, params, pilo.WithResponseInfo(&info))
//	// info.RequestID; info.Created() is false when the event was already recorded
func WithResponseInfo(info *ResponseInfo) RequestOption {
	return func(o *requestOptions) { o.info = info }
}

// Page is a page of a list: every list answer of the API.
type Page interface {
	// NextCursor is the cursor of the next page, nil on the last page.
	NextCursor() *string
}

// ForEachPage reads a list page after page: it calls list with the options of the next page
// (none, then WithCursor) and each with the page it answered, until the last page or an error.
//
//	err := pilo.ForEachPage(func(page ...pilo.RequestOption) (*pilo.OrganizationsListMembersResponse, error) {
//		return client.Organizations.ListMembers(ctx, organizationID, append(page, as)...)
//	}, func(page *pilo.OrganizationsListMembersResponse) error {
//		members = append(members, page.Items...)
//		return nil
//	})
func ForEachPage[P Page](list func(page ...RequestOption) (P, error), each func(page P) error) error {
	var options []RequestOption
	for {
		page, err := list(options...)
		if err != nil {
			return err
		}
		if err := each(page); err != nil {
			return err
		}
		next := page.NextCursor()
		if next == nil {
			return nil
		}
		options = []RequestOption{WithCursor(*next)}
	}
}

// Ptr returns a pointer to v: the optional fields of a request are pointers.
func Ptr[T any](v T) *T {
	return &v
}
