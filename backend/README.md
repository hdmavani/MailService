# MailService backend

The Go code behind MailService: `maild` (the server: API, dashboard, storage, sending, backups),
`create-admin` and `import-eml`.

```bash
go test ./...                                    # tests
go build -o bin/maild ./cmd/maild                # API only; ../scripts/build.sh embeds the dashboard too
cp configs/maild.example.yaml configs/maild.yaml # then set auth.jwt_secret
./bin/maild
```

Everything else is in the [Development guide](../docs/DEVELOPMENT.md) and the
[Configuration reference](../docs/CONFIGURATION.md).
