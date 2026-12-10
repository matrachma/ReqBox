# 0002: SNAP auth as a declarative auth type

## Status

Accepted

## Context

Indonesian bank APIs following Bank Indonesia's SNAP convention (the first case is a partner bank's spec held privately by the maintainer) require every request to carry a computed `X-SIGNATURE`:

- **B2B access token:** SHA256withRSA over `clientId|X-TIMESTAMP` using the merchant's PKCS#8 private key, lowercase hex.
- **Transactions:** HMAC-SHA512 with the client secret over `METHOD:path:accessToken:lowerhex(sha256(minifiedBody)):X-TIMESTAMP`, lowercase hex. The body sent must be the same minified string that was hashed.
- `X-TIMESTAMP` is `yyyy-MM-ddTHH:mm:ss+07:00`. `Z` and milliseconds are rejected, as is a skew over 120 s.

ReqBox had no way to compute derived values, and its dynamic variables were re-evaluated at every occurrence, so a value could not be used both in a header and in a signature.

We considered three mechanisms: a declarative auth type, template functions (`{{$hmacSha512(...)}}`), and JavaScript pre-request scripts (goja). Templates are long and error-prone to type on a 360 px screen. Scripts add a large dependency and a second language for users to debug. SNAP is a national standard, so one well-built preset serves many banks.

## Decision

1. **SNAP auth is an auth type** (`auth.type = "snap"`) with a mode: `asymmetric` (B2B token) or `symmetric` (transaction). It is applied server-side during execution, after variable interpolation and before the executor sends.
2. **Auth owns only the headers that take part in the signature.** Asymmetric sets `X-TIMESTAMP`, `X-CLIENT-KEY`, `X-SIGNATURE`. Symmetric sets `X-TIMESTAMP`, `Authorization: Bearer`, `X-SIGNATURE`. `X-PARTNER-ID`, `X-EXTERNAL-ID` and `Content-Type` stay ordinary headers. The UI pre-fills them once as templates when SNAP is chosen.
3. **Auth-generated headers override manual headers** with the same name (case-insensitive), like Bearer does today. The UI marks the overridden manual header.
4. **SNAP auth generates its own timestamp** with a configurable UTC offset (default `+07:00`), with no milliseconds.
5. **Dynamic variables are evaluated once per execution.** All occurrences of the same dynamic variable (with the same argument) in one execution get the same value. This changes previous behaviour, where each occurrence was re-evaluated. Adds `{{$randomDigits:N}}`.
6. **Symmetric signature minifies and sends the body.** Whitespace outside strings is removed and field order is kept. An empty body hashes the empty string. Fields that SNAP forbids (`null`, `""`, `{}`, `[]`) produce **warnings, not rewrites**. ReqBox is a testing tool and must be able to send what the user wrote.
7. **The signed path is the final URL's path** (after interpolation, without host or query), as sent. There is no override.
8. **Secrets live in environment variables flagged `secret`.** This flag already exists: values are masked in the UI and excluded from backups unless requested. The private key is accepted as bare base64 PKCS#8, PEM PKCS#8 or PEM PKCS#1. Encrypted keys are rejected with a dedicated error, since there is nowhere to store a passphrase. Whitespace is stripped first, so a pasted PEM works in a one-line input. An invalid key fails in-band (HTTP 200 + `error`).
9. **Every SNAP execution returns a signature trace** (string to sign, body hash, minified body, generated headers, warnings, never secrets). It is shown in the response panel, persisted with the history entry, and can be copied as a signed cURL.
10. **Code exporters emit commented placeholders** for SNAP-generated headers. They never emit signing code per language.

## Consequences

- One preset covers every SNAP bank. A non-SNAP scheme needs another auth type, or a later decision to add scripting.
- The once-per-execution rule can change results for anyone relying on two different `{{$uuid}}` values in one request. This was judged rare, and the old behaviour was arguably a bug.
- Token refresh is manual: run the token request, and an extraction stores `accessToken`. Request chaining, auth inherited from a collection or folder, Postman pre-request script import, and signed-path override are deferred.
- The server clock matters: a phone with a skewed clock will be rejected by the bank. The signature trace shows the timestamp used, so this is diagnosable.
