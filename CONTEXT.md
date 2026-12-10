# ReqBox

A self-hosted, mobile-first API client. This glossary covers the terms that have a specific meaning in ReqBox; general HTTP vocabulary is not repeated here.

## Language

### Requests and execution

**Request spec**:
The full, as-authored description of a request (method, URL, params, headers, auth, body, options, extractions). Stored unresolved, so `{{variables}}` survive.
_Avoid_: request config, request definition

**Execution**:
One run of a request spec through `POST /api/execute`: resolve variables, sign, pick a proxy, send, extract, log to history.
_Avoid_: call, invocation

**Dynamic variable**:
A built-in `{{$name}}` variable whose value is generated rather than stored, e.g. `{{$uuid}}`, `{{$randomDigits:20}}`. Each distinct dynamic variable is evaluated **once per execution**, so every occurrence within one execution gets the same value.
_Avoid_: function, magic variable

**Extraction**:
A rule that copies a value from a response (body JSONPath, header, or status) into an environment variable.

### SNAP auth

**SNAP auth**:
An auth type that signs a request following Bank Indonesia's SNAP (Standar Nasional Open API Pembayaran) convention. It generates its own headers rather than the user typing them. Has two modes: asymmetric signature and symmetric signature.
_Avoid_: signature profile, signer preset, pre-request script

**Asymmetric signature**:
The SNAP auth mode for the B2B access-token request. Signs `clientId|timestamp` with SHA256withRSA using the merchant's private key. Sets `X-TIMESTAMP`, `X-CLIENT-KEY`, `X-SIGNATURE`.
_Avoid_: RSA mode, token mode

**Symmetric signature**:
The SNAP auth mode for transaction requests. Signs the string to sign with HMAC-SHA512 using the client secret. Sets `X-TIMESTAMP`, `Authorization: Bearer <token>`, `X-SIGNATURE`.
_Avoid_: HMAC mode, transaction mode

**String to sign**:
The exact string SNAP auth feeds to the signing algorithm. Asymmetric: `clientId + "|" + timestamp`. Symmetric: `METHOD:path:accessToken:lowerhex(sha256(minifiedBody)):timestamp`.

**Minified body**:
The JSON request body with insignificant whitespace removed and field order preserved. Under symmetric signature it is both hashed and sent, so the two are byte-identical.
_Avoid_: compact body, normalized body

**Signed request**:
A request after SNAP auth has added its headers and minified the body: what actually goes on the wire.

**Signature trace**:
The debugging record of one signed request: string to sign, body hash, minified body, generated headers, and warnings. Never contains the private key or client secret. Shown in the response panel and kept in history.
_Avoid_: signature log, debug info

## Relationships

- An **Execution** resolves **Dynamic variables** once, then applies **SNAP auth** (if selected) to produce a **Signed request** and a **Signature trace**
- **SNAP auth** has exactly one mode: **Asymmetric signature** or **Symmetric signature**
- A **Symmetric signature** consumes the access token that an **Extraction** on the asymmetric request stored in the environment

## Example dialogue

> **Dev:** "The bank says our signature is invalid on the wallet-level query."
> **Domain expert:** "Open the **Signature trace** for that **Execution**. Compare the **String to sign** with theirs. Usually the path differs, or the **Minified body** isn't what you expected."

## Flagged ambiguities

- "timestamp" in the bank spec means the SNAP `X-TIMESTAMP` value (`yyyy-MM-ddTHH:mm:ss+07:00`), not `{{$timestamp}}` (unix seconds). SNAP auth generates its own; users don't template it.
