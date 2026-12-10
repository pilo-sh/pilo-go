# Pilo Go SDK

Go SDK of the Pilo runtime API, for an application's backend: typed operations generated from the API's OpenAPI contract, a typed `*pilo.Error` for the API's error envelope, and the verification of Pilo's signed webhooks. Go 1.22+, standard library only.

```go
import pilo "github.com/pilo-sh/pilo-go"

client, err := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))

signedIn, err := client.Auth.SignIn(ctx,
	pilo.AuthSignInParams{Email: email, Password: password}, pilo.WithClientIP(visitorIP))
organizations, err := client.Organizations.List(ctx, pilo.WithSessionToken(signedIn.Session.Token))
```

Guide (flows, errors, webhooks, what is not covered): [`docs/SDK.md`](GUIDE.md).

`models_gen.go`, `services_gen.go` and `codes_gen.go` are generated from `apps/api/openapi.json` by `pnpm sdks:generate`: do not edit them.
