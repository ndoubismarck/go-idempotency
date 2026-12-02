# Frameworks

## net/http, chi, gorilla/mux

`Middleware.Handler` is standard `func(http.Handler) http.Handler` middleware.

```go
// net/http
http.ListenAndServe(":8080", mw.Handler(mux))

// chi
r := chi.NewRouter()
r.Use(mw.Handler)

// gorilla/mux
r := mux.NewRouter()
r.Use(mw.Handler)
```

Apply it to a subset of routes by wrapping only those routes or route groups.

## Gin

```sh
go get github.com/ndoubismarck/go-idempotency/adapters/idemgin
```

```go
router := gin.New()
router.Use(gin.Recovery(), authMiddleware, idemgin.Middleware(mw))
```

- Duplicate and rejected requests abort the rest of the handler chain.
- `c.AbortWithStatusJSON` responses are stored and replayed like any other.
- Register it after `gin.Recovery()` so a panic releases the key before Recovery writes its 500.

## Echo

```sh
go get github.com/ndoubismarck/go-idempotency/adapters/idemecho
```

```go
e := echo.New()
e.Use(middleware.Recover(), authMiddleware, idemecho.Middleware(mw))
```

Use this adapter instead of `echo.WrapMiddleware(mw.Handler)`. Echo renders errors returned by handlers (such as `echo.NewHTTPError(400, ...)`) after all middleware has finished. With `WrapMiddleware`, the idempotency middleware would see no response and store an empty 200, so every retry would get a blank success. The adapter renders handler errors inside the middleware, so the real error response is stored and replayed.

## Ordering

Put the idempotency middleware:

- **after** authentication, if you use `WithKeyScope` with a user ID from the request context;
- **after** panic recovery, so a panic unwinds through it and releases the key;
- **before** your handlers and any middleware that writes the response body.
