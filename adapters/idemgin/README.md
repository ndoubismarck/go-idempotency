# go-idempotency for Gin

Gin adapter for [go-idempotency](https://github.com/ndoubismarck/go-idempotency).

```sh
go get github.com/ndoubismarck/go-idempotency/adapters/idemgin
```

```go
router.Use(gin.Recovery(), idemgin.Middleware(idempotency.New(store)))
```

See [docs/frameworks.md](https://github.com/ndoubismarck/go-idempotency/blob/main/docs/frameworks.md#gin).
