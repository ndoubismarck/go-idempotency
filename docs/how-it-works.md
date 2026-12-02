# How it works

## Request flow

1. **Filter.** Requests with an unprotected method (by default anything other than `POST` and `PATCH`) pass straight through.
2. **Read the key.** The `Idempotency-Key` header is read. Missing keys pass through, or get `400` with `WithRequiredKey(true)`. Keys longer than 255 characters get `400`.
3. **Fingerprint.** The body is read (up to `WithMaxBodySize`) and restored for your handler. Method, path, query and body are hashed with SHA-256.
4. **Lock.** The middleware asks the store to atomically create an "in progress" record for the key, tagged with a random lock token. Only one request can win this.
5. **Existing record?**
   - different fingerprint: `422`
   - still in progress: `409` with `Retry-After: 1`
   - completed: the stored status, headers and body are written back, with `Idempotent-Replayed: true`
6. **Run.** The winner runs your handler. The response streams to the client as normal while a copy is captured.
7. **Store or release.**
   - status accepted by `WithCacheable` (default: below 500) and within `WithMaxResponseSize`: the response is stored for `WithTTL`
   - otherwise, or if the handler panics: the key is released so the client can retry

## Lock tokens

Every request gets a random token when it takes the lock, and only the holder of that token can complete or release the key.

This matters when a handler runs longer than `WithLockTimeout`. The lock expires, a retry takes the key over with a new token, and when the slow original request finishes, its attempt to store a response is rejected (`ErrLockLost`). The newer request's result wins and nothing is overwritten.

## Expiry

| Record | Lifetime |
|---|---|
| In progress | `WithLockTimeout` (default 30s), so a crashed request frees its key |
| Completed | `WithTTL` (default 24h) |

Expired records are treated as absent by every store. Redis expires keys itself, the memory store runs a background sweeper, and the Postgres store offers `DeleteExpired` and `RunCleanup` to reclaim space.

## Client disconnects

If the client disconnects mid-request, your handler keeps running (unless it watches the request context), and the response is still stored. The client's retry then gets the stored result rather than running the operation twice.

## What gets stored

Status code, all response headers except `Date`, and the body. Replays add `Idempotent-Replayed: true`.

Headers are stored as-is, so a `Set-Cookie` on the first response is replayed on every retry. If a header should be fresh on each response (a session cookie, a request ID), set it in a middleware that runs outside the idempotency one.

## Store failures

If the store is down when a request arrives, the client gets `503` and the handler does not run. If it goes down after the handler has run, the client still gets the real response, but it can't be saved, and a retry will run the handler again. Use `WithStoreErrorHandler` to log or count those cases.
