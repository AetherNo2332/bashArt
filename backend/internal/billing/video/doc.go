// Package video holds the pure video billing formulas: pixel-frame Token
// estimates, dimension resolution and reference-video billing decisions.
//
// It has no knowledge of HTTP, repositories, users or tasks, and it must not
// import internal/app or internal/service. Callers reach it through the
// internal/billing facade.
package video
