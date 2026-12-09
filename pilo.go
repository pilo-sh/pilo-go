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
	sessionToken string
	clientIP     string
	requestID    string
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

// WithRequestID sends a correlation id of yours (x-request-id): Pilo returns it in its errors
// and writes it in its logs. Letters, digits, ".", "_" and "-", 128 characters at most; anything
// else is replaced by an id Pilo generates.
func WithRequestID(id string) RequestOption {
	return func(o *requestOptions) { o.requestID = id }
}

// Ptr returns a pointer to v: the optional fields of a request are pointers.
func Ptr[T any](v T) *T {
	return &v
}
