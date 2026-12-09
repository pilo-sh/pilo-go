package pilo

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Standard Webhooks, as Pilo signs its outbound events.
const (
	webhookIDHeader         = "Webhook-Id"
	webhookTimestampHeader  = "Webhook-Timestamp"
	webhookSignatureHeader  = "Webhook-Signature"
	webhookSecretPrefix     = "whsec_"
	webhookSignatureVersion = "v1"
)

// DefaultWebhookTolerance is how far the signed time may be from now, either way: an old
// capture cannot be replayed.
const DefaultWebhookTolerance = 5 * time.Minute

// ErrWebhookVerification is what every refusal of VerifyWebhook wraps: the request must not be
// trusted. Answer 400 and do nothing.
var ErrWebhookVerification = errors.New("pilo: webhook verification failed")

// WebhookEvent is an event Pilo sent, once its signature is verified.
type WebhookEvent struct {
	// ID is the event's id (the webhook-id header): deliveries are at least once, deduplicate
	// on it.
	ID string
	// Type says what happened, for example "subscription.started".
	Type string
	// Timestamp is when Pilo recorded the change.
	Timestamp time.Time
	// Data holds ids and the few fields needed to route the event: decode it for its Type.
	Data json.RawMessage
}

type webhookOptions struct {
	tolerance time.Duration
	now       func() time.Time
}

// WebhookOption configures VerifyWebhook.
type WebhookOption func(*webhookOptions)

// WithWebhookTolerance replaces DefaultWebhookTolerance.
func WithWebhookTolerance(tolerance time.Duration) WebhookOption {
	return func(o *webhookOptions) { o.tolerance = tolerance }
}

func webhookRefusal(reason string) error {
	return fmt.Errorf("%w: %s", ErrWebhookVerification, reason)
}

// VerifyWebhook verifies an event Pilo sent to one of your endpoints (Standard Webhooks:
// HMAC-SHA256 of "id.timestamp.body" with the endpoint's secret, whsec_…) and returns it. Any
// refusal wraps ErrWebhookVerification. Pass the body exactly as received: a re-serialized JSON
// no longer matches.
//
//	body, _ := io.ReadAll(r.Body)
//	event, err := pilo.VerifyWebhook(secret, r.Header, body)
func VerifyWebhook(secret string, headers http.Header, body []byte, opts ...WebhookOption) (*WebhookEvent, error) {
	options := webhookOptions{tolerance: DefaultWebhookTolerance, now: time.Now}
	for _, opt := range opts {
		opt(&options)
	}

	id := headers.Get(webhookIDHeader)
	timestamp := headers.Get(webhookTimestampHeader)
	signatures := headers.Get(webhookSignatureHeader)
	if id == "" || timestamp == "" || signatures == "" {
		return nil, webhookRefusal("missing signature headers")
	}

	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, webhookSecretPrefix))
	if err != nil || len(key) == 0 {
		return nil, webhookRefusal("invalid signing secret")
	}

	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || seconds < 0 {
		return nil, webhookRefusal("invalid timestamp")
	}
	if age := options.now().Sub(time.Unix(seconds, 0)); age > options.tolerance || age < -options.tolerance {
		return nil, webhookRefusal("timestamp outside the tolerance")
	}

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	// Several signatures may be listed (a secret being rotated): any valid one is enough. Each
	// is compared in constant time, and all of them are, whichever matches.
	valid := false
	for _, candidate := range strings.Fields(signatures) {
		version, value, found := strings.Cut(candidate, ",")
		if !found || version != webhookSignatureVersion {
			continue
		}
		signature, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			continue
		}
		if hmac.Equal(signature, expected) {
			valid = true
		}
	}
	if !valid {
		return nil, webhookRefusal("invalid signature")
	}

	var event struct {
		Type      *string         `json:"type"`
		Timestamp *time.Time      `json:"timestamp"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &event); err != nil || event.Type == nil || event.Timestamp == nil {
		return nil, webhookRefusal("the body is not an event")
	}
	return &WebhookEvent{ID: id, Type: *event.Type, Timestamp: *event.Timestamp, Data: event.Data}, nil
}
