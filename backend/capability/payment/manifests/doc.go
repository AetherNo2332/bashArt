// Package manifests holds the single source of truth for payment channel
// configuration: the JSON files beside this file. No other package may carry
// a second copy of the channel ids, labels, checkout modes, configuration
// fields or callback vocabularies. generated.go is compiled from those JSON
// files so the binary needs no runtime file IO.
package manifests

// Regenerate the compiled declaration set from backend/ with:
//
//	go run ./capability/payment/manifests/gen
//
// go generate from this directory runs the same generator via ./gen.
//go:generate go run ./gen
