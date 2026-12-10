package service

import agentapp "yingce/backend/internal/ecommerceagent/application"

// EcommerceAgentNotFound preserves the ecommerce owner's missing-record
// classification for HTTP consumers without exposing persistence errors.
var EcommerceAgentNotFound = agentapp.IsNotFound
