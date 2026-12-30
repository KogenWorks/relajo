# Relajo

Relajo is a tool for running and tracking coding agent sessions on your own machines: one Go binary, `rel`, and a library.

It is early and not ready for use. There is nothing to install yet.

## Development

Go 1.27.2 and, for the race detector, a C compiler are required.

```sh
gofmt -l .
go vet ./...
go test -race ./...
go build ./...
```

## License

[Apache-2.0](LICENSE)
