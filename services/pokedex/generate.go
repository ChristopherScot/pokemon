package main

// Your generators go here, as //go:generate directives. `go generate
// ./...` runs them and CI fails on a diff, so a generator invoked from
// a Makefile step alone escapes that gate.
//
// This file is yours: `homelabctl regen` never rewrites it, so what
// you add here survives. The clients are generated from
// generate_clients.go, which regen does rewrite.

// The database layer: internal/dbgen, from migrations/ and queries/ as
// sqlc.yaml configures. Pinned because sqlc stamps its version into
// every file it writes, and the CI diff only means something if every
// machine produces the same bytes.
//
//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
