package main

import "testing"

func TestG8_RejectsTickerPollingInCapability(t *testing.T) {
	got := runRule(t, "G8", map[string]string{
		"capability/audit/journal/journal.go": `package journal

import "time"

func wait() {
	ticker := time.NewTicker(time.Second)
	_ = ticker
}
`,
	})
	wantFinding(t, got, "time.NewTicker")
}

func TestG8_RejectsTimerPollingInModules(t *testing.T) {
	got := runRule(t, "G8", map[string]string{
		"modules/canvas/node/node.go": `package node

import "time"

func sleepThen() <-chan time.Time { return time.After(time.Second) }
`,
	})
	wantFinding(t, got, "time.After")
}

func TestG8_RejectsTickAndAfterFunc(t *testing.T) {
	got := runRule(t, "G8", map[string]string{
		"capability/billing/invoice/invoice.go": `package invoice

import "time"

func poll(stop chan struct{}) {
	for range time.Tick(time.Second) {
		_ = stop
	}
}

func retry() { time.AfterFunc(time.Second, func() {}) }
`,
	})
	wantFinding(t, got, "time.Tick")
	wantFinding(t, got, "time.AfterFunc")
}

func TestG8_RosterOwnerIsAllowed(t *testing.T) {
	wantClean(t, runRule(t, "G8", map[string]string{
		"capability/generation/polling/polling.go": `package polling

import "time"

func poll() <-chan time.Time { return time.After(time.Second) }
`,
		"capability/generation/polling/internal/polling.go": `package internal

import "time"

func loop() *time.Ticker { return time.NewTicker(time.Second) }
`,
	}))
}

func TestG8_AssemblyFoundationAndTestsAreOutOfScope(t *testing.T) {
	wantClean(t, runRule(t, "G8", map[string]string{
		"assembly/maintenance.go": `package assembly

import "time"

func loop() *time.Ticker { return time.NewTicker(time.Second) }
`,
		"foundation/clock/clock.go": `package clock

import "time"

func After(d time.Duration) <-chan time.Time { return time.After(d) }
`,
		"capability/audit/journal/journal_test.go": `package journal

import (
	"testing"
	"time"
)

func TestDeadline(t *testing.T) { <-time.After(time.Second) }
`,
	}))
}