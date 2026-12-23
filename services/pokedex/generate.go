package main

// Keep service generators here. homelabctl regen overwrites
// generate_clients.go.

// Pin sqlc because its version appears in every generated header.
//
//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
