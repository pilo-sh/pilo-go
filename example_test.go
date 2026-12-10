package pilo_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	pilo "github.com/pilo-sh/pilo-go"
)

// Sign up with an email code, then act for the signed-in person.
func Example() {
	ctx := context.Background()
	client, err := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))
	if err != nil {
		panic(err)
	}
	visitor := pilo.WithClientIP("203.0.113.7")

	if _, err := client.Auth.SignUp(ctx, pilo.AuthSignUpParams{
		Email: "ada@example.com", Password: "a long password", FirstName: "Ada", Locale: "en",
	}, visitor); err != nil {
		panic(err)
	}
	signedIn, err := client.Auth.VerifySignUp(ctx,
		pilo.AuthVerifySignUpParams{Email: "ada@example.com", Code: "123456"}, visitor)
	if err != nil {
		panic(err)
	}

	as := pilo.WithSessionToken(signedIn.Session.Token)
	organizations, err := client.Organizations.List(ctx, as)
	if err != nil {
		panic(err)
	}
	for _, organization := range organizations.Items {
		fmt.Println(organization.ID, organization.Permissions)
	}
}

// OAuth: start on your sign-in page, finish on your callback page.
func ExampleAuthService_StartOAuth() {
	ctx := context.Background()
	client, _ := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))

	started, err := client.Auth.StartOAuth(ctx, "github", pilo.AuthStartOAuthParams{Locale: pilo.Ptr("en")},
		pilo.WithClientIP("203.0.113.7"))
	if err != nil {
		panic(err)
	}
	// Bind started.State to the browser (a cookie), then redirect to started.URL.
	state, code := started.State, "the code the provider put on your callback page"

	signedIn, err := client.Auth.CompleteOAuth(ctx, "github",
		pilo.AuthCompleteOAuthParams{State: state, Code: pilo.Ptr(code)},
		pilo.WithClientIP("203.0.113.7"))
	if err != nil {
		panic(err)
	}
	fmt.Println(signedIn.Account.Email)
}

// Members, roles and invitations of an organization.
func ExampleOrganizationsService_Invite() {
	ctx := context.Background()
	client, _ := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))
	as := pilo.WithSessionToken("the session token of the signed-in person")

	team, err := client.Organizations.Create(ctx,
		pilo.OrganizationsCreateParams{Kind: pilo.Ptr("TEAM"), Name: pilo.Ptr("Acme")}, as)
	if err != nil {
		panic(err)
	}
	roles, err := client.Organizations.ListRoles(ctx, team.ID, as)
	if err != nil {
		panic(err)
	}
	invitation, err := client.Organizations.Invite(ctx, team.ID,
		pilo.OrganizationsInviteParams{Email: "grace@example.com", RoleID: roles.Items[0].ID}, as)
	if err != nil {
		panic(err)
	}
	fmt.Println(invitation.Status)

	// On your invitation page, signed in as the invited person:
	organization, err := client.Invitations.Accept(ctx, pilo.InvitationsAcceptParams{Token: "the link's token"}, as)
	if err != nil {
		panic(err)
	}
	members, err := client.Organizations.ListMembers(ctx, organization.ID, as)
	if err != nil {
		panic(err)
	}
	fmt.Println(len(members.Items))
}

// A refusal of the API is an *Error; a request without an answer a *TransportError.
func ExampleError() {
	ctx := context.Background()
	client, _ := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))

	_, err := client.Auth.SignIn(ctx,
		pilo.AuthSignInParams{Email: "ada@example.com", Password: "wrong"},
		pilo.WithClientIP("203.0.113.7"))

	var apiErr *pilo.Error
	var transportErr *pilo.TransportError
	switch {
	case errors.As(err, &apiErr):
		fmt.Println(apiErr.Status, apiErr.Code, apiErr.RequestID, apiErr.Details, apiErr.RetryAfter)
	case errors.As(err, &transportErr):
		fmt.Println("no answer from Pilo:", transportErr)
	}
	if pilo.IsCode(err, "INVALID_CREDENTIALS") {
		fmt.Println("wrong email or password")
	}
}

// An endpoint receiving Pilo's signed events.
func ExampleVerifyWebhook() {
	http.HandleFunc("/webhooks/pilo", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "", http.StatusBadRequest)
			return
		}
		event, err := pilo.VerifyWebhook(os.Getenv("PILO_WEBHOOK_SECRET"), r.Header, body)
		if err != nil {
			http.Error(w, "", http.StatusBadRequest)
			return
		}
		fmt.Println(event.ID, event.Type, event.Timestamp, string(event.Data))
		w.WriteHeader(http.StatusNoContent)
	})
}
