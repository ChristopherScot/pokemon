package main

// Add service-specific //go:generate directives here. CI runs
// `go generate ./...` and checks the resulting diff. Keep local directives
// out of generate_clients.go because `homelabctl regen` rewrites it.

// sqlc builds internal/dbgen from migrations and queries. Pin the
// version because each generated file includes it in the header.
//
//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
