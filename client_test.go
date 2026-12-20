package pilo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	testAPIKey       = "sk_test_never_in_an_error"
	testSessionToken = "session-token-never-in-an-error"
)

type received struct {
	method string
	uri    string
	header http.Header
	body   string
}

// serverAnswering starts a local server that records the request and answers with status and
// body, and returns a client of it.
func serverAnswering(t *testing.T, status int, body string, headers map[string]string) (*Client, *received) {
	t.Helper()
	got := &received{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		*got = received{method: r.Method, uri: r.RequestURI, header: r.Header.Clone(), body: string(payload)}
		for name, value := range headers {
			w.Header().Set(name, value)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL+"/", testAPIKey, WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, got
}

func TestNewClientRefusesWhatCannotWork(t *testing.T) {
	for _, baseURL := range []string{"", "api.example.com", "ftp://api.example.com", "https://"} {
		if _, err := NewClient(baseURL, testAPIKey); err == nil {
			t.Errorf("NewClient(%q) accepted a base URL that is not one", baseURL)
		}
	}
	if _, err := NewClient("https://api.example.com", ""); err == nil {
		t.Error("NewClient accepted an empty API key")
	}
}

func TestSignUpSendsTheKeyTheBodyAndTheVisitorAddress(t *testing.T) {
	client, got := serverAnswering(t, http.StatusAccepted, `{"email":"ada@example.com","retryAfter":60}`, nil)

	sent, err := client.Auth.SignUp(context.Background(), AuthSignUpParams{
		Email: "ada@example.com", Password: "a long password", FirstName: "Ada", Locale: "en",
	}, WithClientIP("203.0.113.7"))
	if err != nil {
		t.Fatalf("SignUp: %v", err)
	}

	if sent.Email != "ada@example.com" || sent.RetryAfter != 60 {
		t.Errorf("answer = %+v", sent)
	}
	if got.method != http.MethodPost || got.uri != "/v1/auth/sign-up" {
		t.Errorf("request = %s %s", got.method, got.uri)
	}
	if value := got.header.Get("Authorization"); value != "Bearer "+testAPIKey {
		t.Errorf("Authorization = %q", value)
	}
	if value := got.header.Get("X-Client-Ip"); value != "203.0.113.7" {
		t.Errorf("x-client-ip = %q", value)
	}
	if value := got.header.Get("Content-Type"); value != "application/json" {
		t.Errorf("Content-Type = %q", value)
	}
	if _, present := got.header["X-Session-Token"]; present {
		t.Error("a session token was sent without WithSessionToken")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(got.body), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if len(body) != 4 || body["email"] != "ada@example.com" || body["firstName"] != "Ada" {
		t.Errorf("body = %s", got.body)
	}
}

func TestSessionCallsCarryTheSessionTokenAndTheRequestID(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK, `{"items":[{"id":"org_1","kind":"TEAM","name":"Acme",
		"createdBy":"usr_1","createdAt":"2026-01-15T12:00:00.000Z","updatedAt":"2026-01-15T12:00:00.000Z",
		"membershipId":"mem_1","role":{"id":"rol_builtin_owner","name":"Owner"},"permissions":["members.invite"]}]}`, nil)

	organizations, err := client.Organizations.List(context.Background(),
		WithSessionToken(testSessionToken), WithRequestID("req_mine"))
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if got.method != http.MethodGet || got.uri != "/v1/organizations" || got.body != "" {
		t.Errorf("request = %s %s %q", got.method, got.uri, got.body)
	}
	if value := got.header.Get("X-Session-Token"); value != testSessionToken {
		t.Errorf("x-session-token = %q", value)
	}
	if value := got.header.Get("X-Request-Id"); value != "req_mine" {
		t.Errorf("x-request-id = %q", value)
	}
	if len(organizations.Items) != 1 {
		t.Fatalf("items = %+v", organizations.Items)
	}
	organization := organizations.Items[0]
	if organization.ID != "org_1" || organization.Name == nil || *organization.Name != "Acme" ||
		organization.Role.ID != "rol_builtin_owner" || organization.Permissions[0] != "members.invite" {
		t.Errorf("organization = %+v", organization)
	}
	if want := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC); !organization.CreatedAt.Equal(want) {
		t.Errorf("createdAt = %v", organization.CreatedAt)
	}
}

func TestIdentifiersAreEscapedInThePathAndTheQueryFollows(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK, `{}`, nil)
	if _, err := client.Organizations.ChangeMemberRole(context.Background(), "org_1", "mem/2 ?",
		OrganizationsChangeMemberRoleParams{RoleID: "rol_builtin_admin"}, WithSessionToken(testSessionToken)); err != nil {
		t.Fatalf("ChangeMemberRole: %v", err)
	}
	if got.method != http.MethodPatch || got.uri != "/v1/organizations/org_1/members/mem%2F2%20%3F" {
		t.Errorf("request = %s %s", got.method, got.uri)
	}
	if got.body != `{"roleId":"rol_builtin_admin"}` {
		t.Errorf("body = %s", got.body)
	}

	paris := time.FixedZone("CET", 3600)
	if _, err := client.Usage.GetUsage(context.Background(), "org_1", UsageGetUsageQuery{
		From: time.Date(2026, 1, 1, 1, 0, 0, 0, paris),
		To:   time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}, WithSessionToken(testSessionToken)); err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if want := "/v1/organizations/org_1/usage?from=2026-01-01T00%3A00%3A00Z&to=2026-02-01T00%3A00%3A00Z"; got.uri != want {
		t.Errorf("uri = %s, want %s", got.uri, want)
	}

	if _, err := client.Catalog.ListProducts(context.Background(), CatalogListProductsQuery{Market: "FR"}); err != nil {
		t.Fatalf("ListProducts: %v", err)
	}
	if got.uri != "/v1/catalog/products?market=FR" {
		t.Errorf("uri = %s", got.uri)
	}
}

func TestAnIdentifierThatWouldChangeTheRouteIsRefusedBeforeAnyRequest(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK, `{}`, nil)
	for _, id := range []string{"", ".", ".."} {
		if _, err := client.Organizations.Get(context.Background(), id, WithSessionToken(testSessionToken)); err == nil {
			t.Errorf("Get(%q) was sent", id)
		}
	}
	if got.method != "" {
		t.Error("a request reached the server")
	}
}

func TestNoContentAnswersNothing(t *testing.T) {
	client, got := serverAnswering(t, http.StatusNoContent, "", nil)
	if err := client.Auth.SignOut(context.Background(), WithSessionToken(testSessionToken)); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if got.method != http.MethodPost || got.uri != "/v1/auth/sign-out" {
		t.Errorf("request = %s %s", got.method, got.uri)
	}
}

func TestRequestFieldsLeftOutSetAndNull(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK, `{}`, nil)
	ctx := context.Background()

	if _, err := client.Account.Update(ctx, AccountUpdateParams{}, WithSessionToken(testSessionToken)); err != nil {
		t.Fatal(err)
	}
	if got.body != `{}` {
		t.Errorf("nothing set: body = %s", got.body)
	}
	if _, err := client.Account.Update(ctx, AccountUpdateParams{FirstName: Ptr("Ada"), AvatarURL: Null[string]()},
		WithSessionToken(testSessionToken)); err != nil {
		t.Fatal(err)
	}
	if got.body != `{"firstName":"Ada","avatarUrl":null}` {
		t.Errorf("null: body = %s", got.body)
	}
	if _, err := client.Account.Update(ctx, AccountUpdateParams{AvatarURL: Value("https://example.com/a.png")},
		WithSessionToken(testSessionToken)); err != nil {
		t.Fatal(err)
	}
	if got.body != `{"avatarUrl":"https://example.com/a.png"}` {
		t.Errorf("value: body = %s", got.body)
	}
}

func TestRequestDatesAreSentInUTC(t *testing.T) {
	client, got := serverAnswering(t, http.StatusCreated, `{}`, nil)
	paris := time.FixedZone("CET", 3600)
	if _, err := client.Usage.ReportEvent(context.Background(), UsageReportEventParams{
		ID:             Ptr("op_1"),
		OrganizationID: "org_1",
		OccurredAt:     time.Date(2026, 1, 15, 13, 0, 0, 0, paris),
		Items:          []UsageReportEventParamsItem{{Meter: "tokens", Quantity: 12}},
	}); err != nil {
		t.Fatalf("ReportEvent: %v", err)
	}
	if !strings.Contains(got.body, `"occurredAt":"2026-01-15T12:00:00Z"`) {
		t.Errorf("body = %s", got.body)
	}
}

func TestTheErrorEnvelopeBecomesAnError(t *testing.T) {
	client, _ := serverAnswering(t, http.StatusUnauthorized,
		`{"code":"INVALID_CREDENTIALS","message":"Invalid email or password","requestId":"req_01jabc","details":{"remainingAttempts":3}}`, nil)

	_, err := client.Auth.SignIn(context.Background(), AuthSignInParams{Email: "ada@example.com", Password: "wrong"},
		WithClientIP("203.0.113.7"))

	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *Error", err)
	}
	if apiErr.Status != 401 || apiErr.Code != "INVALID_CREDENTIALS" || apiErr.Message != "Invalid email or password" ||
		apiErr.RequestID != "req_01jabc" || apiErr.Details["remainingAttempts"] != float64(3) || apiErr.RetryAfter != 0 {
		t.Errorf("error = %+v", apiErr)
	}
	if !IsCode(err, "INVALID_CREDENTIALS") || IsCode(err, "RATE_LIMITED") {
		t.Error("IsCode does not tell the code")
	}
	if want := "pilo: 401 INVALID_CREDENTIALS: Invalid email or password (request req_01jabc)"; err.Error() != want {
		t.Errorf("message = %q", err.Error())
	}
}

func TestRetryAfterComesFromTheHeaderOrTheDetails(t *testing.T) {
	limited := `{"code":"RATE_LIMITED","message":"Too many requests, retry later","requestId":"req_1","details":{"retryAfter":17}}`
	params := AuthResendSignUpCodeParams{Email: "ada@example.com"}

	client, _ := serverAnswering(t, http.StatusTooManyRequests, limited, map[string]string{"Retry-After": "42"})
	_, err := client.Auth.ResendSignUpCode(context.Background(), params, WithClientIP("203.0.113.7"))
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.RetryAfter != 42*time.Second {
		t.Errorf("header: error = %+v", err)
	}

	client, _ = serverAnswering(t, http.StatusTooManyRequests, limited, nil)
	_, err = client.Auth.ResendSignUpCode(context.Background(), params, WithClientIP("203.0.113.7"))
	if !errors.As(err, &apiErr) || apiErr.RetryAfter != 17*time.Second {
		t.Errorf("details: error = %+v", err)
	}

	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	if wait, ok := retryAfter("Thu, 15 Jan 2026 12:00:30 GMT", now); !ok || wait != 30*time.Second {
		t.Errorf("date: wait = %v, %v", wait, ok)
	}
	if _, ok := retryAfter("soon", now); ok {
		t.Error("an unreadable Retry-After was read")
	}
}

func TestAnAnswerThatIsNotTheEnvelopeIsStillAnError(t *testing.T) {
	client, _ := serverAnswering(t, http.StatusBadGateway, `<html>Bad gateway</html>`,
		map[string]string{"X-Request-Id": "req_from_header"})
	_, err := client.Catalog.ListProducts(context.Background(), CatalogListProductsQuery{})
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *Error", err)
	}
	if apiErr.Status != 502 || apiErr.Code != "UNKNOWN_ERROR" || apiErr.Message != "Pilo answered 502" ||
		apiErr.RequestID != "req_from_header" {
		t.Errorf("error = %+v", apiErr)
	}
}

func TestARequestWithoutAnAnswerIsATransportError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	client, err := NewClient(server.URL, testAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	server.Close()

	_, err = client.Billing.GetCheckoutLink(context.Background(), "a-link-token-never-in-an-error")

	var transportErr *TransportError
	if !errors.As(err, &transportErr) {
		t.Fatalf("err = %v, want a *TransportError", err)
	}
	var apiErr *Error
	if errors.As(err, &apiErr) {
		t.Error("a transport failure is not an answer of Pilo")
	}
	if transportErr.Method != http.MethodGet || transportErr.Route != "/v1/checkout-links/{token}" {
		t.Errorf("error = %+v", transportErr)
	}
	for _, secret := range []string{testAPIKey, "a-link-token-never-in-an-error", server.URL} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the message quotes %q: %s", secret, err)
		}
	}
}

func TestTheContextEndsTheCall(t *testing.T) {
	client, _ := serverAnswering(t, http.StatusOK, `{}`, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Account.Get(ctx, WithSessionToken(testSessionToken))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestNoSecretInAnError(t *testing.T) {
	password := "a-password-never-in-an-error"
	answers := []struct {
		status int
		body   string
	}{
		{http.StatusUnauthorized, `{"code":"UNAUTHENTICATED","message":"Missing or invalid credentials","requestId":"req_1"}`},
		{http.StatusOK, `not json`},
		{http.StatusInternalServerError, ``},
	}
	for _, answer := range answers {
		client, _ := serverAnswering(t, answer.status, answer.body, nil)
		_, err := client.Auth.SignIn(context.Background(), AuthSignInParams{Email: "ada@example.com", Password: password},
			WithClientIP("203.0.113.7"), WithSessionToken(testSessionToken))
		if err == nil {
			t.Fatalf("status %d: no error", answer.status)
		}
		for _, secret := range []string{testAPIKey, testSessionToken, password} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("status %d: the message quotes a secret: %s", answer.status, err)
			}
		}
	}
}

// What the contract declares since #395, as the SDK exposes it.

func TestAListIsPagedByOptions(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK,
		`{"items":[{"id":"mem_1"}],"pageInfo":{"nextCursor":"next"}}`, nil)
	ctx := context.Background()

	page, err := client.Organizations.ListMembers(ctx, "org_1",
		WithSessionToken(testSessionToken), WithLimit(1), WithCursor("abc"))
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if got.uri != "/v1/organizations/org_1/members?cursor=abc&limit=1" {
		t.Errorf("uri = %s", got.uri)
	}
	if next := page.NextCursor(); next == nil || *next != "next" || len(page.Items) != 1 {
		t.Errorf("page = %+v", page)
	}

	// A list with a query of its own keeps it; without a page nothing is added.
	if _, err := client.Catalog.ListProducts(ctx, CatalogListProductsQuery{Locale: "fr"}, WithLimit(10)); err != nil {
		t.Fatal(err)
	}
	if got.uri != "/v1/catalog/products?limit=10&locale=fr" {
		t.Errorf("uri = %s", got.uri)
	}
	if _, err := client.Organizations.List(ctx, WithSessionToken(testSessionToken)); err != nil {
		t.Fatal(err)
	}
	if got.uri != "/v1/organizations" {
		t.Errorf("uri = %s", got.uri)
	}
}

func TestForEachPageFollowsTheCursors(t *testing.T) {
	pages := map[string]string{
		"":   `{"items":[{"id":"mem_1"},{"id":"mem_2"}],"pageInfo":{"nextCursor":"c2"}}`,
		"c2": `{"items":[{"id":"mem_3"}],"pageInfo":{"nextCursor":null}}`,
	}
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		_, _ = io.WriteString(w, pages[r.URL.Query().Get("cursor")])
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, testAPIKey, WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	list := func(page ...RequestOption) (*OrganizationsListMembersResponse, error) {
		return client.Organizations.ListMembers(context.Background(), "org_1",
			append(page, WithSessionToken(testSessionToken), WithLimit(2))...)
	}
	err = ForEachPage(list, func(page *OrganizationsListMembersResponse) error {
		for _, member := range page.Items {
			ids = append(ids, member.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ForEachPage: %v", err)
	}
	if strings.Join(ids, ",") != "mem_1,mem_2,mem_3" || strings.Join(asked, " ") != "limit=2 cursor=c2&limit=2" {
		t.Errorf("ids = %v, asked = %v", ids, asked)
	}

	// An error of the callback, or of a page, stops the reading.
	stop := errors.New("stop")
	asked = nil
	if err := ForEachPage(list, func(*OrganizationsListMembersResponse) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("err = %v", err)
	}
	if len(asked) != 1 {
		t.Errorf("asked = %v", asked)
	}
}

func TestResponseInfoTellsTheRequestIDAndACreateFromItsReplay(t *testing.T) {
	params := UsageReportEventParams{
		OrganizationID: "org_1",
		OccurredAt:     time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		Items:          []UsageReportEventParamsItem{{Meter: "tokens", Quantity: 1}},
	}
	var info ResponseInfo

	client, got := serverAnswering(t, http.StatusCreated, `{"id":"uev_1"}`, map[string]string{"X-Request-Id": "req_42"})
	if _, err := client.Usage.ReportEvent(context.Background(), params,
		WithIdempotencyKey("run-1"), WithResponseInfo(&info)); err != nil {
		t.Fatalf("ReportEvent: %v", err)
	}
	if info.Status != 201 || !info.Created() || info.RequestID != "req_42" {
		t.Errorf("info = %+v", info)
	}
	// The key travels in the header: the field of the params is left out.
	if got.header.Get("Idempotency-Key") != "run-1" || strings.Contains(got.body, `"id"`) {
		t.Errorf("header = %q, body = %s", got.header.Get("Idempotency-Key"), got.body)
	}

	client, got = serverAnswering(t, http.StatusOK, `{"id":"uev_1"}`, nil)
	params.ID = Ptr("run-1")
	if _, err := client.Usage.ReportEvent(context.Background(), params, WithResponseInfo(&info)); err != nil {
		t.Fatalf("ReportEvent: %v", err)
	}
	if info.Status != 200 || info.Created() || got.header.Get("Idempotency-Key") != "" ||
		!strings.Contains(got.body, `"id":"run-1"`) {
		t.Errorf("info = %+v, body = %s", info, got.body)
	}

	// An error answered by Pilo fills it too.
	client, _ = serverAnswering(t, http.StatusConflict,
		`{"code":"USAGE_EVENT_CONFLICT","message":"no","requestId":"req_43"}`, map[string]string{"X-Request-Id": "req_43"})
	_, err := client.Usage.ReportEvent(context.Background(), params, WithResponseInfo(&info))
	if !IsCode(err, CodeUsageEventConflict) || info.Status != 409 || info.RequestID != "req_43" {
		t.Errorf("err = %v, info = %+v", err, info)
	}
}

func TestTheVisitorAddressIsRequiredBeforeAnyRequest(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK, `{"url":"https://provider","state":"s"}`, nil)
	ctx := context.Background()

	calls := map[string]func(opts ...RequestOption) error{
		"StartOAuth": func(opts ...RequestOption) error {
			_, err := client.Auth.StartOAuth(ctx, "github", AuthStartOAuthParams{}, opts...)
			return err
		},
		"ResendSignUpCode": func(opts ...RequestOption) error {
			_, err := client.Auth.ResendSignUpCode(ctx, AuthResendSignUpCodeParams{Email: "ada@example.com"}, opts...)
			return err
		},
		"ResendEmailChangeCode": func(opts ...RequestOption) error {
			_, err := client.Account.ResendEmailChangeCode(ctx, append(opts, WithSessionToken(testSessionToken))...)
			return err
		},
	}
	for name, call := range calls {
		err := call()
		var apiErr *Error
		if err == nil || errors.As(err, &apiErr) || !strings.Contains(err.Error(), "WithClientIP is required") {
			t.Errorf("%s without the address: err = %v", name, err)
		}
		if got.method != "" {
			t.Errorf("%s without the address sent a request", name)
		}
		if err := call(WithClientIP("203.0.113.7")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got.header.Get("X-Client-Ip") != "203.0.113.7" {
			t.Errorf("%s: address = %q", name, got.header.Get("X-Client-Ip"))
		}
		*got = received{}
	}
}

func TestTheErrorCodesAreConstants(t *testing.T) {
	client, _ := serverAnswering(t, http.StatusUnauthorized,
		`{"code":"INVALID_CREDENTIALS","message":"no","requestId":"req_1"}`, nil)
	_, err := client.Auth.SignIn(context.Background(), AuthSignInParams{Email: "ada@example.com", Password: "x"},
		WithClientIP("203.0.113.7"))
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeInvalidCredentials || !IsCode(err, CodeInvalidCredentials) {
		t.Errorf("err = %v", err)
	}
	// A code stays a string: one this SDK does not list still compares.
	if CodeClientIPRequired != "CLIENT_IP_REQUIRED" || CodeOAuthDenied != "OAUTH_DENIED" || IsCode(err, "A_CODE_OF_TOMORROW") {
		t.Error("codes")
	}
}

func TestAFileIsSentAsItIsWithItsOwnType(t *testing.T) {
	client, got := serverAnswering(t, http.StatusOK, `{"id":"org_1","kind":"TEAM","name":"Acme",
		"logoUrl":"/v1/organization-logos/olg_1","createdBy":"usr_1","createdAt":"2026-01-15T12:00:00.000Z",
		"updatedAt":"2026-01-15T12:00:00.000Z","membershipId":"mem_1",
		"role":{"id":"rol_builtin_owner","name":"Owner"},"permissions":[]}`, nil)

	organization, err := client.Organizations.UploadLogo(context.Background(), "org_1",
		File{ContentType: "image/png", Bytes: []byte{0x89, 'P', 'N', 'G'}}, WithSessionToken(testSessionToken))
	if err != nil {
		t.Fatalf("UploadLogo: %v", err)
	}

	if got.method != http.MethodPut || got.uri != "/v1/organizations/org_1/logo" || got.body != "\x89PNG" {
		t.Errorf("request = %s %s %q", got.method, got.uri, got.body)
	}
	if value := got.header.Get("Content-Type"); value != "image/png" {
		t.Errorf("content-type = %q", value)
	}
	if organization.LogoURL == nil || *organization.LogoURL != "/v1/organization-logos/olg_1" {
		t.Errorf("logoUrl = %v", organization.LogoURL)
	}
}
