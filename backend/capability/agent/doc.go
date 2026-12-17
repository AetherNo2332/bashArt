// Package agent is a retired migration-ownership marker only.
//
// The historical 00034-00038_agent.sql migrations are already applied and are
// retained byte-for-byte for deployed schemas; the G6 ownership guard requires
// their filename owner to exist. The Agent runtime, store, HTTP surfaces and
// worker loop were retired to the Node worker in R02b; nothing imports this
// package and it exposes no API, store or behavior.
package agent
