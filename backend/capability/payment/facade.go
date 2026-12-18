package payment

import "bashart/backend/capability/payment/api"

// Pay is the checkout, callback and reconciliation contract the Module implements.
type Pay = api.Pay

// Maintenance is the narrow operational surface the scheduler reaches.
type Maintenance = api.Maintenance
