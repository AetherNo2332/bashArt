package api

import "errors"

var (
	ErrNotFound          = errors.New("channeladmin: record not found")
	ErrInvalidChannel    = errors.New("channeladmin: invalid channel")
	ErrUnsafeURL         = errors.New("channeladmin: unsafe base URL")
	ErrUnsafeProxy       = errors.New("channeladmin: proxy URL is not allowed")
	ErrScopeForbidden    = errors.New("channeladmin: only system scope channels are supported")
	ErrSecretRequired    = errors.New("channeladmin: API key is required")
	ErrInvalidModel      = errors.New("channeladmin: invalid channel model")
	ErrInvalidPriceTier  = errors.New("channeladmin: invalid price tier")
	ErrPriceTierNotFound = errors.New("channeladmin: no matching price tier")
	ErrInvalidCallLog    = errors.New("channeladmin: invalid call log")
	ErrConflict          = errors.New("channeladmin: conflicting record")
	ErrOutboundUnavailable = errors.New("channeladmin: outbound fetch/probe is not wired")
	ErrInvalidTransfer   = errors.New("channeladmin: invalid channel transfer file")
)
