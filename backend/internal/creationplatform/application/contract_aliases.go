package application

import cp "yingce/backend/internal/creationplatform"

type ContractService = cp.Service

var AsError = cp.AsError
var BuildQuote = cp.BuildQuote

type BusinessRef = cp.BusinessRef
type Caller = cp.Caller
type Capability = cp.Capability

const CapabilityVideo = cp.CapabilityVideo
const CodeActionNotAllowed = cp.CodeActionNotAllowed
const CodeActiveTaskLimit = cp.CodeActiveTaskLimit
const CodeCostLimitExceeded = cp.CodeCostLimitExceeded
const CodeForbidden = cp.CodeForbidden
const CodeInsufficientCredits = cp.CodeInsufficientCredits
const CodeInvalidRequest = cp.CodeInvalidRequest
const CodeModelNotSupported = cp.CodeModelNotSupported
const CodeModelUnavailable = cp.CodeModelUnavailable
const CodeNotFound = cp.CodeNotFound
const CodeQuoteExpired = cp.CodeQuoteExpired
const CodeUnauthorized = cp.CodeUnauthorized
const CodeUnavailable = cp.CodeUnavailable

var DeriveOperation = cp.DeriveOperation

type Error = cp.Error
type ErrorCode = cp.ErrorCode
type GenerationGateway = cp.GenerationGateway
type GenerationRequest = cp.GenerationRequest
type ModelCatalog = cp.ModelCatalog

var NewError = cp.NewError
var NormalizeApplication = cp.NormalizeApplication

type PricingFacts = cp.PricingFacts
type Quote = cp.Quote

var QuoteHash = cp.QuoteHash

type ReferenceService = cp.ReferenceService

var NewReferenceService = cp.NewReferenceService
var ErrReferenceNotFound = cp.ErrReferenceNotFound

type SubmitReceipt = cp.SubmitReceipt

var TaskType = cp.TaskType
var WithinCostLimit = cp.WithinCostLimit
