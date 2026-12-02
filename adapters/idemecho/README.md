# go-idempotency for Echo

Echo adapter for [go-idempotency](https://github.com/ndoubismarck/go-idempotency). Use it instead of `echo.WrapMiddleware`, which would store empty 200s in place of handler errors.

```sh
go get github.com/ndoubismarck/go-idempotency/adapters/idemecho
```

```go
e.Use(middleware.Recover(), idemecho.Middleware(idempotency.New(store)))
```

See [docs/frameworks.md](https://github.com/ndoubismarck/go-idempotency/blob/main/docs/frameworks.md#echo).
