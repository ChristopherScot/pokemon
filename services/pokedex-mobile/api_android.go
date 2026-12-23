//go:build android

package main

// Android uses the deployed API because loopback points to the phone.
const defaultAPI = "https://pokemon.home.chrisscotmartin.com/api"
