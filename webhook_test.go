package pilo

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"
)

// Signed by Pilo's own signing code (sdks/scripts/lib/webhook-vectors.mjs); the TypeScript SDK
// verifies the same file.
type webhookVectors struct {
	Now              int64  `json:"now"`
	ToleranceSeconds int64  `json:"toleranceSeconds"`
	SecretPrefix     string `json:"secretPrefix"`
	Cases            []struct {
		Name           string            `json:"name"`
		SecretBase64   string            `json:"secretBase64"`
		SecretPrefixed bool              `json:"secretPrefixed"`
		Headers        map[string]string `json:"headers"`
		Body           string            `json:"body"`
		Valid          bool              `json:"valid"`
		Event          struct {
			ID        string    `json:"id"`
			Type      string    `json:"type"`
			Timestamp time.Time `json:"timestamp"`
		} `json:"event"`
	} `json:"cases"`
}

func loadWebhookVectors(t *testing.T) webhookVectors {
	t.Helper()
	content, err := os.ReadFile("testdata/webhook-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors webhookVectors
	if err := json.Unmarshal(content, &vectors); err != nil {
		t.Fatal(err)
	}
	return vectors
}

func at(seconds int64) WebhookOption {
	return func(o *webhookOptions) { o.now = func() time.Time { return time.Unix(seconds, 0) } }
}

func TestVerifyWebhookAgainstTheVectorsPiloSigned(t *testing.T) {
	vectors := loadWebhookVectors(t)
	if time.Duration(vectors.ToleranceSeconds)*time.Second != DefaultWebhookTolerance {
		t.Fatalf("the vectors assume a tolerance of %ds", vectors.ToleranceSeconds)
	}
	valid, invalid := 0, 0
	for _, vector := range vectors.Cases {
		t.Run(vector.Name, func(t *testing.T) {
			secret := vector.SecretBase64
			if vector.SecretPrefixed {
				secret = vectors.SecretPrefix + secret
			}
			headers := http.Header{}
			for name, value := range vector.Headers {
				headers.Set(name, value)
			}

			event, err := VerifyWebhook(secret, headers, []byte(vector.Body), at(vectors.Now))

			if !vector.Valid {
				invalid++
				if !errors.Is(err, ErrWebhookVerification) {
					t.Fatalf("err = %v, want ErrWebhookVerification", err)
				}
				if event != nil {
					t.Error("a refused webhook gave an event")
				}
				return
			}
			valid++
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if event.ID != vector.Event.ID || event.Type != vector.Event.Type || !event.Timestamp.Equal(vector.Event.Timestamp) {
				t.Errorf("event = %+v, want %+v", event, vector.Event)
			}
			var sent struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal([]byte(vector.Body), &sent); err != nil || string(sent.Data) != string(event.Data) {
				t.Errorf("data = %s", event.Data)
			}
		})
	}
	if valid < 4 || invalid < 9 {
		t.Errorf("vectors: %d valid, %d invalid", valid, invalid)
	}
}

func TestVerifyWebhookAppliesTheToleranceItIsGiven(t *testing.T) {
	vectors := loadWebhookVectors(t)
	vector := vectors.Cases[0]
	headers := http.Header{}
	for name, value := range vector.Headers {
		headers.Set(name, value)
	}
	secret := vectors.SecretPrefix + vector.SecretBase64

	if _, err := VerifyWebhook(secret, headers, []byte(vector.Body), at(vectors.Now), WithWebhookTolerance(time.Second)); !errors.Is(err, ErrWebhookVerification) {
		t.Errorf("err = %v, want a refusal", err)
	}
	if _, err := VerifyWebhook(secret, headers, []byte(vector.Body), at(vectors.Now+3600), WithWebhookTolerance(2*time.Hour)); err != nil {
		t.Errorf("refused within the tolerance: %v", err)
	}
	// Without a clock of the test: the vectors are long past.
	if _, err := VerifyWebhook(secret, headers, []byte(vector.Body)); !errors.Is(err, ErrWebhookVerification) {
		t.Errorf("err = %v, want a refusal", err)
	}
}
