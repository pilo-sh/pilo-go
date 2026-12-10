# Pilo — SDKs

Two SDKs of the **runtime API** live in this repository, generated from the OpenAPI contract (`apps/api/openapi.json`):

```text
sdks/typescript   @pilo-sh/sdk                       TypeScript, ESM, `fetch` only
sdks/go           github.com/pilo-sh/pilo-go    Go 1.22+, standard library only
```

Both are **server-side** SDKs: your backend calls Pilo with a secret API key (`sk_…`), and acts for a signed-in person by passing their session token. The runtime API has no publishable key, so neither SDK belongs in code shipped to a browser.

They cover every operation of the runtime audience, and nothing else: the admin API (`/v1/admin/*`), the operator API (`/v1/operator/*`), health checks and the payment providers' webhooks are not in them (see [What the SDKs do not cover](#what-the-sdks-do-not-cover)).

## Install

Both are public, under the MIT licence:

```bash
npm install @pilo-sh/sdk                         # Node 20+, or any runtime with fetch and Web Crypto
go get github.com/pilo-sh/pilo-go@latest         # Go 1.22+
```

SDK versions are Pilo's: the SDK of release `X.Y.Z` is generated from that release's contract. Within a major version the API only adds (docs/API.md → Versioning), so an older SDK keeps working against a newer instance.

## Configure

Create an API key in the console with the scopes your backend needs (docs/API.md → Authentication): typically `auth.flows` and `users.act`, plus the areas your application uses.

```ts
import { createPilo } from '@pilo-sh/sdk';

const pilo = createPilo({
  baseUrl: 'https://api.example.com',
  apiKey: process.env.PILO_API_KEY!,
  // fetch: an instrumented fetch, or one for a runtime without a global fetch
});
```

```go
import pilo "github.com/pilo-sh/pilo-go"

client, err := pilo.NewClient("https://api.example.com", os.Getenv("PILO_API_KEY"))
// pilo.WithHTTPClient(&http.Client{Timeout: 10 * time.Second}) sets timeouts and transport
```

What accompanies one call:

| | TypeScript (last argument) | Go (trailing options) | Sent as |
| --- | --- | --- | --- |
| The signed-in person | `sessionToken` | `pilo.WithSessionToken(token)` | `x-session-token` |
| The visitor's IP address | `clientIp` | `pilo.WithClientIP(ip)` | `x-client-ip` |
| Your correlation id | `requestId` | `pilo.WithRequestID(id)` | `x-request-id` |
| One page of a list | `limit`, `cursor` | `pilo.WithLimit(n)`, `pilo.WithCursor(c)` | `?limit=&cursor=` |
| The idempotency key of a create | `idempotencyKey` | `pilo.WithIdempotencyKey(key)` | `Idempotency-Key` |
| Cancellation | `signal` | the `context.Context` | |

- The **session token** is returned once by sign-in, sign-up verification, password reset and the OAuth callback. Keep it in your own httpOnly cookie; Pilo sets none.
- The **visitor's address** is required by every rate-limited route of sign-in and of the account: the ones a visitor reaches before signing in (sign-up and its code resend, sign-in, password reset, starting and finishing OAuth, forms) and the ones where a signed-in person proves their password or asks for or proves a code (password, email change and its code resend, account deletion). Pilo rate-limits on it, and trusts it because the request carries a valid key. Without it they answer `400 CLIENT_IP_REQUIRED`.
- In TypeScript the contract's requirements are types: a call that acts for a person does not compile without `sessionToken`, nor a visitor's call without `clientIp`. In Go each method's documentation says which option it requires, and a call that requires `WithClientIP` returns an error before any request when it is missing.
- The **request id** comes back with every answer. On an error it is `error.requestId` / `apiErr.RequestID`; on a success, ask for it: `await call.withResponse()` gives `{ data, status, requestId }` in TypeScript (the call itself still resolves to the body), `pilo.WithResponseInfo(&info)` fills `info.Status` and `info.RequestID` in Go.

Methods are grouped by resource, with the same names in both languages (`pilo.organizations.listMembers` / `client.Organizations.ListMembers`):

```text
auth                 checkEmail signUp resendSignUpCode verifySignUp signIn signOut getSession
                     requestPasswordReset inspectPasswordReset completePasswordReset
                     listOAuthProviders startOAuth completeOAuth
account              get update changePassword startEmailChange resendEmailChangeCode
                     verifyEmailChange cancelEmailChange delete
organizations        list create get update delete convertToTeam listMembers changeMemberRole
                     removeMember listRoles listInvitations invite revokeInvitation
                     listAccessRequests requestAccess acceptAccessRequest refuseAccessRequest
                     cancelAccessRequest
invitations          list inspect accept decline
projects             list create listShared get update delete pin unpin listMembers addMember
                     changeMemberRole removeMember listInvitations invite revokeInvitation
                     listAccessRequests requestAccess acceptAccessRequest refuseAccessRequest
                     cancelAccessRequest
projectInvitations   list inspect accept decline
catalog              listProducts getProduct
commerce             getEntitlements listSubscriptions listPurchases listAllocations
billing              createCheckout getCheckout listSubscriptions changeSubscription
                     cancelSubscription openPortal getCheckoutLink
usage                reportEvent getCredits getUsage reserveCredits getReservation
                     settleReservation releaseReservation
earlyAccess          request describe
contact              send
```

Arguments are, in order: the identifiers of the path, the body, the query, then the call's options. The names are the contract's: each operation's `operationId` is `<resource>.<method>` (`organizations.listMembers`), and the models are its named schemas (`Organization`, `Member`, `Role`, `Invitation`, `Account`, `Session`, `PageInfo`…).

## Flows

The examples assume `pilo` / `client` from above, `ip` the visitor's address and `ctx` a `context.Context`.

### Sign up with an email code

```ts
// 1. Create the account: Pilo emails a 6-digit code.
await pilo.auth.signUp(
  { email: 'ada@example.com', password, firstName: 'Ada', locale: 'en' },
  { clientIp: ip },
);
// (the person asks for another code: at most one per minute)
await pilo.auth.resendSignUpCode({ email: 'ada@example.com' }, { clientIp: ip });

// 2. Verify the code: the email is verified and the person is signed in.
const { session, account } = await pilo.auth.verifySignUp(
  { email: 'ada@example.com', code: '123456' },
  { clientIp: ip },
);
// Keep session.token in your httpOnly cookie, until session.expiresAt.
```

```go
_, err := client.Auth.SignUp(ctx, pilo.AuthSignUpParams{
	Email: "ada@example.com", Password: password, FirstName: "Ada", Locale: "en",
}, pilo.WithClientIP(ip))

signedIn, err := client.Auth.VerifySignUp(ctx,
	pilo.AuthVerifySignUpParams{Email: "ada@example.com", Code: "123456"},
	pilo.WithClientIP(ip))
// Keep signedIn.Session.Token in your httpOnly cookie, until signedIn.Session.ExpiresAt.
```

### Sign in, read the session, sign out

```ts
const { session } = await pilo.auth.signIn({ email, password }, { clientIp: ip });

// On each request of the person: who is this token, with which access.
const current = await pilo.auth.getSession({ sessionToken: session.token });
console.log(current.account.email, current.session.expiresAt);

await pilo.auth.signOut({ sessionToken: session.token });
```

```go
signedIn, err := client.Auth.SignIn(ctx,
	pilo.AuthSignInParams{Email: email, Password: password}, pilo.WithClientIP(ip))

as := pilo.WithSessionToken(signedIn.Session.Token)
current, err := client.Auth.GetSession(ctx, as)
fmt.Println(current.Account.Email, current.Session.ExpiresAt)

err = client.Auth.SignOut(ctx, as)
```

### Account: password, email address, deletion

The signed-in person changes their own account. Each change that proves the current password or a code also needs the visitor's address, for rate limiting.

```ts
const as = { sessionToken: session.token, clientIp: ip };

// Password: the other sessions end, this one stays valid.
await pilo.account.changePassword({ currentPassword, newPassword }, as);

// Email address: a 6-digit code goes to the new address; the account keeps its address meanwhile.
await pilo.account.startEmailChange({ email: 'ada@new.example.com', currentPassword }, as);
(await pilo.account.get({ sessionToken: session.token })).pendingEmail; // 'ada@new.example.com'
// (another code, at most one per minute; or give up)
await pilo.account.resendEmailChangeCode(as);
await pilo.account.cancelEmailChange({ sessionToken: session.token });
// The code changes the address: the other sessions end, the previous address is told.
const account = await pilo.account.verifyEmailChange({ code: '123456' }, as);

// Deletion: refused while organizations block it, which the error lists.
try {
  await pilo.account.delete({ currentPassword }, as);
} catch (error) {
  if (error instanceof PiloError && error.code === 'ACCOUNT_OWNS_ORGANIZATIONS') {
    error.details?.organizations; // [{ id, kind: 'TEAM', name }]: transfer or delete them first
  } else if (error instanceof PiloError && error.code === 'INVALID_CURRENT_PASSWORD') {
    error.details?.remainingAttempts; // then TOO_MANY_ATTEMPTS, with error.retryAfter
  } else {
    throw error;
  }
}
```

```go
as := []pilo.RequestOption{pilo.WithSessionToken(token), pilo.WithClientIP(ip)}

err := client.Account.ChangePassword(ctx,
	pilo.AccountChangePasswordParams{CurrentPassword: current, NewPassword: next}, as...)

sent, err := client.Account.StartEmailChange(ctx,
	pilo.AccountStartEmailChangeParams{Email: "ada@new.example.com", CurrentPassword: current}, as...)
// sent.RetryAfter seconds before ResendEmailChangeCode; CancelEmailChange gives up.
sent, err = client.Account.ResendEmailChangeCode(ctx, as...)
account, err := client.Account.VerifyEmailChange(ctx,
	pilo.AccountVerifyEmailChangeParams{Code: "123456"}, as...)
// account.Email is the new address, account.PendingEmail is nil again.

err = client.Account.Delete(ctx, pilo.AccountDeleteParams{CurrentPassword: current}, as...)
var apiErr *pilo.Error
if errors.As(err, &apiErr) && apiErr.Code == "ACCOUNT_OWNS_ORGANIZATIONS" {
	// apiErr.Details["organizations"]: the organizations to transfer or delete first.
}
```

An account that signs in with a provider only has no password: these calls answer `409 PASSWORD_NOT_SET` until it sets one with the password reset.

### OAuth (GitHub, Google…)

The providers are instance data, configured in the console. Your backend starts the sign-in, redirects the browser, and finishes it on your callback page.

```ts
const { items } = await pilo.auth.listOAuthProviders(); // what to show on the sign-in page

// Start: bind `state` to the browser (a cookie), then redirect to `url`.
const { url, state } = await pilo.auth.startOAuth('github', { locale: 'en' }, { clientIp: ip });

// Callback: check the state against the cookie, then pass what the provider sent.
const { session, account } = await pilo.auth.completeOAuth(
  'github',
  { state: query.state, code: query.code, error: query.error },
  { clientIp: ip },
);
```

```go
started, err := client.Auth.StartOAuth(ctx, "github",
	pilo.AuthStartOAuthParams{Locale: pilo.Ptr("en")}, pilo.WithClientIP(ip))
// Bind started.State to the browser (a cookie), then redirect to started.URL.

signedIn, err := client.Auth.CompleteOAuth(ctx, "github",
	pilo.AuthCompleteOAuthParams{State: state, Code: pilo.Ptr(code)},
	pilo.WithClientIP(ip))
```

### Organizations, members and roles

```ts
const as = { sessionToken };

const { items: organizations } = await pilo.organizations.list(as);
const team = await pilo.organizations.create({ kind: 'TEAM', name: 'Acme' }, as);

const { items: members } = await pilo.organizations.listMembers(team.id, as);
const { items: roles } = await pilo.organizations.listRoles(team.id, as);

const admin = roles.find((role) => role.key === 'admin')!;
await pilo.organizations.changeMemberRole(team.id, members[0]!.id, { roleId: admin.id }, as);
await pilo.organizations.removeMember(team.id, members[0]!.id, as);
```

```go
as := pilo.WithSessionToken(sessionToken)

organizations, err := client.Organizations.List(ctx, as)
team, err := client.Organizations.Create(ctx,
	pilo.OrganizationsCreateParams{Kind: pilo.Ptr("TEAM"), Name: pilo.Ptr("Acme")}, as)

members, err := client.Organizations.ListMembers(ctx, team.ID, as)
roles, err := client.Organizations.ListRoles(ctx, team.ID, as)

_, err = client.Organizations.ChangeMemberRole(ctx, team.ID, members.Items[0].ID,
	pilo.OrganizationsChangeMemberRoleParams{RoleID: roles.Items[0].ID}, as)
err = client.Organizations.RemoveMember(ctx, team.ID, members.Items[0].ID, as)
```

`organization.permissions` (`Permissions`) lists what the signed-in person may do there: decide on it, not on the role's name.

### Invitations

```ts
// A member with members.invite invites an email with a role; Pilo emails the link.
const invitation = await pilo.organizations.invite(
  organizationId,
  { email: 'grace@example.com', roleId },
  as,
);
await pilo.organizations.listInvitations(organizationId, as);
await pilo.organizations.revokeInvitation(organizationId, invitation.id, as);

// On your invitation page: what the link is about, before signing in…
const pending = await pilo.invitations.inspect({ token });
// …then, signed in as the invited person:
const organization = await pilo.invitations.accept({ token }, as);
// or: await pilo.invitations.decline({ token }, as);
// Without the link, from the person's own list below (their email address must be verified):
// await pilo.invitations.acceptById(invitationId, as);

// The invitations waiting for the signed-in person.
const { items } = await pilo.invitations.list(as);
```

```go
invitation, err := client.Organizations.Invite(ctx, organizationID,
	pilo.OrganizationsInviteParams{Email: "grace@example.com", RoleID: roleID}, as)

pending, err := client.Invitations.Inspect(ctx, pilo.InvitationsInspectParams{Token: token})
organization, err := client.Invitations.Accept(ctx, pilo.InvitationsAcceptParams{Token: token}, as)
// Without the link: organization, err := client.Invitations.AcceptById(ctx, invitationID, as)

mine, err := client.Invitations.List(ctx, as)
```

### Reading organizations without a person

A background job has no signed-in person. With a key holding `organizations.read`, your backend reads an organization, its members and its pending invitations by itself, for example to resynchronize after a missed `member.removed` or `organization.deleted` event. No session token; nothing here changes anything.

```ts
const organization = await pilo.directory.getOrganization(organizationId); // 404 once deleted
const { items: members } = await pilo.directory.listMembers(organizationId);
const { items: pending } = await pilo.directory.listInvitations(organizationId);
const { items: memberships } = await pilo.directory.listAccountOrganizations(accountId);
```

```go
organization, err := client.Directory.GetOrganization(ctx, organizationID)
members, err := client.Directory.ListMembers(ctx, organizationID)
pending, err := client.Directory.ListInvitations(ctx, organizationID)
memberships, err := client.Directory.ListAccountOrganizations(ctx, accountID)
```

### Lists and pages

Every list answers at most 100 items, in a stable order, with `pageInfo.nextCursor`: the cursor of the next page, `null` on the last one. A list that fits in a page needs nothing more. `limit` (1 to 100, default 100) and `cursor` are options of the call.

```ts
import { paginate } from '@pilo-sh/sdk';

// One page, then the next.
const first = await pilo.organizations.listMembers(organizationId, { sessionToken, limit: 50 });
if (first.pageInfo.nextCursor !== null) {
  await pilo.organizations.listMembers(organizationId, {
    sessionToken,
    limit: 50,
    cursor: first.pageInfo.nextCursor,
  });
}

// Every item, one request per page, made as the loop advances.
for await (const member of paginate((page) =>
  pilo.directory.listMembers(organizationId, { ...page }),
)) {
  // member.id, member.role…
}
```

```go
first, err := client.Organizations.ListMembers(ctx, organizationID, as, pilo.WithLimit(50))
if next := first.NextCursor(); next != nil {
	second, err := client.Organizations.ListMembers(ctx, organizationID, as,
		pilo.WithLimit(50), pilo.WithCursor(*next))
}

// Every page, until the last one or an error.
var members []pilo.Member
err = pilo.ForEachPage(func(page ...pilo.RequestOption) (*pilo.DirectoryListMembersResponse, error) {
	return client.Directory.ListMembers(ctx, organizationID, page...)
}, func(page *pilo.DirectoryListMembersResponse) error {
	members = append(members, page.Items...)
	return nil
})
```

A cursor is opaque: pass it back as it is, to the same list. It stays usable when the list changed meanwhile (an item added is read on a later page; the item the cursor names removed: the page starts with what followed it). What is not a cursor answers `400 INVALID_REQUEST`.

### Creates that may be retried

A usage event and a credit reservation carry an idempotency key: sent again with the same content, Pilo answers the first result instead of recording twice. Pass the key as an option (the `Idempotency-Key` header) or in the body field that always carried it (`id`, `idempotencyKey`); sending both is fine when they are equal. The answer tells a create (`201`) from a replay (`200`), as do the early-access and access requests, which replay on the person rather than on a key.

```ts
const { data: event, created, requestId } = await pilo.usage
  .reportEvent({ organizationId, occurredAt, items }, { idempotencyKey: 'task_123:llm' })
  .withResponse();
// created is false when the event was already recorded.
```

```go
var info pilo.ResponseInfo
event, err := client.Usage.ReportEvent(ctx, params,
	pilo.WithIdempotencyKey("task_123:llm"), pilo.WithResponseInfo(&info))
// info.Created() is false when the event was already recorded; info.RequestID.
```

### Optional and nullable fields in Go

An optional request field is a pointer (`pilo.Ptr("Acme")`); a nil one is left out. Where the API tells "absent" from "null" (a `PATCH` that removes a value with `null`), the field is a `*pilo.Nullable[T]`:

```go
client.Account.Update(ctx, pilo.AccountUpdateParams{
	FirstName: pilo.Ptr("Ada"),          // changed
	AvatarURL: pilo.Null[string](),      // removed; pilo.Value("https://…") sets it; nil leaves it
}, as)
```

In an answer, a pointer is a value that may be null or absent. Dates are `time.Time`, sent in UTC.

## Errors

Every refusal of the API is one error carrying Pilo's error envelope (docs/API.md → Errors). Decide on the status and the code, which are stable; the message is for a person.

```ts
import { PiloConnectionError, PiloError } from '@pilo-sh/sdk';

try {
  await pilo.auth.signIn({ email, password }, { clientIp: ip });
} catch (error) {
  if (error instanceof PiloError) {
    error.status;     // 401
    error.code;       // 'INVALID_CREDENTIALS': a PiloErrorCode, or any string of a newer Pilo
    error.message;    // 'Invalid email or password'
    error.requestId;  // 'req_…': quote it when asking about a failure
    error.details;    // { remainingAttempts: 3 }, { fields: [...] }… when Pilo gives one
    error.retryAfter; // seconds to wait, on a 429
  } else if (error instanceof PiloConnectionError) {
    // No answer from Pilo (DNS, connection, TLS): error.cause holds the reason.
  } else {
    throw error; // your own AbortSignal, a programming error
  }
}
```

```go
_, err := client.Auth.SignIn(ctx, params, pilo.WithClientIP(ip))

var apiErr *pilo.Error
var transportErr *pilo.TransportError
switch {
case errors.As(err, &apiErr):
	// apiErr.Status, apiErr.Code, apiErr.Message, apiErr.RequestID, apiErr.Details,
	// apiErr.RetryAfter (a time.Duration, zero unless Pilo says to wait)
case errors.As(err, &transportErr):
	// No answer from Pilo; errors.Is(err, context.DeadlineExceeded) works through it.
}

if pilo.IsCode(err, pilo.CodeInvalidCode) { /* … */ }
```

**Typed codes.** The contract declares, on each operation, the codes each error status may carry. In TypeScript `PiloErrorCode` is the union of all of them, `ErrorCodeOf<'auth.signIn'>` the codes one operation declares, and `isPiloError(error, code)` narrows the error to that code. In Go each code is a constant (`pilo.CodeInvalidCredentials`), and each method's documentation lists the ones its operation answers. `code` stays a string in both: an older SDK meets the codes a newer Pilo adds without breaking.

```ts
import { isPiloError, type ErrorCodeOf } from '@pilo-sh/sdk';

function explain(code: ErrorCodeOf<'auth.signIn'>): string {
  switch (code) {
    case 'INVALID_CREDENTIALS':
      return 'Wrong email or password';
    case 'EMAIL_NOT_VERIFIED':
      return 'Verify your email address first';
    case 'TOO_MANY_ATTEMPTS':
    case 'RATE_LIMITED':
      return 'Too many attempts, try again later';
    default:
      return 'Sign-in is not possible';
  }
}

if (isPiloError(error, 'ACCOUNT_OWNS_ORGANIZATIONS')) {
  error.code; // typed 'ACCOUNT_OWNS_ORGANIZATIONS'
}
```

```go
var apiErr *pilo.Error
if errors.As(err, &apiErr) {
	switch apiErr.Code {
	case pilo.CodeInvalidCredentials:
		// apiErr.Details["remainingAttempts"]
	case pilo.CodeTooManyAttempts, pilo.CodeRateLimited:
		// apiErr.RetryAfter
	}
}
```

A few codes belong to no operation, because the request never reached one or Pilo failed: `NOT_FOUND` (unknown route), `METHOD_NOT_ALLOWED`, `UNSUPPORTED_MEDIA_TYPE`, `PAYLOAD_TOO_LARGE`, `INTERNAL_ERROR`. They are in `PiloErrorCode` and among the Go constants.

- An answer that is not Pilo's envelope (a proxy's error page) is still an error of the same type, with the code `UNKNOWN_ERROR`.
- When nothing answered, nothing says whether Pilo received the request. The SDKs never retry by themselves: retry what is safe to repeat (reads, and the commands that carry an idempotency key, like usage events and credit reservations).
- Errors name the route (`POST /v1/auth/sign-in`), never its values: no key, session token, password or link token reaches a message. Do not log request bodies yourself.

## Verifying a webhook

Pilo signs the events it sends to the endpoints an admin registers ([Standard Webhooks](https://www.standardwebhooks.com/), ADR-018; the events are listed in docs/API.md → Outbound events). Verify each request with the endpoint's signing secret (`whsec_…`) and **the body exactly as received**, before parsing it.

```ts
import { verifyWebhook } from '@pilo-sh/sdk';

export async function POST(request: Request): Promise<Response> {
  let event;
  try {
    event = await verifyWebhook({
      secret: process.env.PILO_WEBHOOK_SECRET!,
      headers: request.headers,
      body: await request.text(),
    });
  } catch {
    return new Response(null, { status: 400 });
  }
  // event.id (deduplicate on it), event.type, event.timestamp, event.data
  return new Response(null, { status: 204 });
}
```

```go
func handle(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "", http.StatusBadRequest)
		return
	}
	event, err := pilo.VerifyWebhook(os.Getenv("PILO_WEBHOOK_SECRET"), r.Header, body)
	if err != nil { // errors.Is(err, pilo.ErrWebhookVerification)
		http.Error(w, "", http.StatusBadRequest)
		return
	}
	// event.ID (deduplicate on it), event.Type, event.Timestamp, event.Data (json.RawMessage)
	w.WriteHeader(http.StatusNoContent)
}
```

The verification checks the three headers, refuses a signed time more than 5 minutes from now either way (`toleranceSeconds` / `pilo.WithWebhookTolerance`), accepts any valid signature of the list (a secret being rotated) and compares in constant time. Deliveries are at least once and unordered: deduplicate on the event's id, and read the current state from the API.

Both SDKs are tested against the same vectors (`sdks/*/testdata/webhook-vectors.json`), which the generation signs with Pilo's own signing code (`libs/domains/webhooks`): a change of the signature that the SDKs do not follow fails CI.

## What the SDKs do not cover

- **The admin API** (`/v1/admin/*`): it serves the console, with the console's session. Configure an instance in the console.
- **The operator API** (`/v1/operator/*`): for an operator serving several applications from one instance (docs/DEPLOY.md → Operator API).
- **Health checks** (`/health/*`) and the **payment providers' webhooks** (`/v1/billing/webhooks/*`), which no application calls with a key.
- **Retries and caching**: one method is one request (`paginate` / `pilo.ForEachPage` make one request per page).

## Changes in 0.4

The contract now names what the SDKs used to name themselves (operations, models, error codes), and two behaviours of the API changed. `0.x`: this is the migration note from 0.3.

**Behaviour of the API (whatever the SDK version)**

- **Lists are paginated.** Every list answers at most 100 items and `pageInfo.nextCursor`. A caller that read a list longer than 100 items in one call now gets its first 100: follow `nextCursor` (see [Lists and pages](#lists-and-pages)). Concerned: `auth.listOAuthProviders`, `organizations.list` / `listMembers` / `listRoles` / `listInvitations` / `listAccessRequests`, `invitations.list`, `directory.listMembers` / `listInvitations` / `listAccountOrganizations`, `projects.list` / `listShared` / `listMembers` / `listInvitations` / `listAccessRequests`, `projectInvitations.list`, `catalog.listProducts`, `commerce.listSubscriptions` / `listPurchases` / `listAllocations`, `billing.listSubscriptions`, `usage.getUsage`.
- **The visitor's address is required on three more routes**, which answer `400 CLIENT_IP_REQUIRED` without it and count their calls per address (30 per 15 minutes): `auth.resendSignUpCode`, `auth.startOAuth`, `account.resendEmailChangeCode`.

**TypeScript (`@pilo-sh/sdk`)**

| Before | Now |
| --- | --- |
| `pilo.auth.resendSignUpCode(body)` | `pilo.auth.resendSignUpCode(body, { clientIp })`: the options are required |
| `pilo.auth.startOAuth(provider, body)` | `pilo.auth.startOAuth(provider, body, { clientIp })` |
| `pilo.account.resendEmailChangeCode({ sessionToken })` | `pilo.account.resendEmailChangeCode({ sessionToken, clientIp })` |
| a list answers `{ items }` | `{ items, pageInfo: { nextCursor } }`; the options of a list accept `limit` and `cursor` |
| `id` (usage event), `idempotencyKey` (reservation) required in the body | optional in the body's type: required there or as the `idempotencyKey` option |
| `PiloError.code: string` | `PiloErrorCode \| (string & {})`: still assignable to `string` |
| `paths['/v1/organizations/{id}…']`, `paths['/v1/directory/organizations/{id}…']` | `{organizationId}` in place of `{id}` |
| `paths['/v1/invitations/{id}/accept']` | `{invitationId}` |
| `paths['/v1/early-access-requests/{id}']` | `{earlyAccessRequestId}` |

- No method was renamed and no argument changed place or name: the path placeholders above are only visible through the exported `paths` type.
- Models: no name changed. New names for shapes that had none: `Session` (the session of `auth.getSession`), `Subscription`, `SubscriptionPendingChange`, `Purchase`, `Allocation`, `PageInfo`. `NamedRef`, `Inviter`, `Requester`, `Period`, `OrganizationRef` are now schemas of the contract, with the same fields.
- New: `call.withResponse()`, `paginate`, `PiloErrorCode`, `ErrorCodeOf`, `OperationName`, `PageOptions`, `IdempotencyOptions`, `PiloResponse`, `PiloCreateResponse`, `PiloPromise`, `PiloPage`. A call returns a `PiloPromise`: a `Promise` of the body, as before, with `withResponse()` beside it.

**Go (`github.com/pilo-sh/pilo-go`)**

| Before | Now |
| --- | --- |
| `client.Auth.ResendSignUpCode(ctx, params)` | add `pilo.WithClientIP(ip)`: an error before any request without it |
| `client.Auth.StartOAuth(ctx, provider, params)` | add `pilo.WithClientIP(ip)` |
| `client.Account.ResendEmailChangeCode(ctx, pilo.WithSessionToken(t))` | add `pilo.WithClientIP(ip)` |
| `UsageReportEventParams.ID string` | `*string` (`pilo.Ptr("…")`), or `pilo.WithIdempotencyKey("…")` and leave it nil |
| `UsageReserveCreditsParams.IdempotencyKey string` | `*string`, or `pilo.WithIdempotencyKey("…")` |
| `AuthGetSessionResponseSession` | `Session` |
| `CommerceListSubscriptionsResponseItem` | `Subscription` |
| `CommerceListSubscriptionsResponseItemPendingChange` | `SubscriptionPendingChange` |
| `CommerceListPurchasesResponseItem` | `Purchase` |
| `CommerceListAllocationsResponseItem` | `Allocation` |

- No method was renamed and no argument changed place or name.
- Every list answer gains `PageInfo PageInfo` and the method `NextCursor() *string`.
- New: `pilo.WithLimit`, `pilo.WithCursor`, `pilo.ForEachPage`, `pilo.Page`, `pilo.WithIdempotencyKey`, `pilo.WithResponseInfo`, `pilo.ResponseInfo`, and the `pilo.Code…` constants (`codes_gen.go`).
- Every operation that requires the visitor's address (the three above and the ones that already did) now refuses a call without `pilo.WithClientIP` before sending it, where the API answered `400 CLIENT_IP_REQUIRED`.

