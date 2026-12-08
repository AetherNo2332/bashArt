// Package materializer writes finished canvas task results back into the canvas
// document. It owns the durable materialization job, media version settlement,
// previs scene results and the host acknowledgement that ends local uncertainty
// waiting.
//
// Dependency direction is canvas -> task contracts. internal/task never imports
// this package: the task-side canvasbinding facade injects it through its
// MaterializerPort, so the capability package keeps no canvas or repository
// dependency while this business domain package may persist through
// internal/repository.
package materializer
