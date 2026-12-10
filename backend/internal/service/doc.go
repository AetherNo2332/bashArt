// Package service is the stable import surface for HTTP and composition
// consumers. Domain types and operations alias their owning packages directly;
// remaining app aliases are migration dependencies, not domain ownership.
// Assembly belongs to cmd/server. This package adds no runtime composition or
// business computation and never depends on a command package.
package service
