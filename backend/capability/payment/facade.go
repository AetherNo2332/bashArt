package payment

import "bashart/backend/capability/payment/api"

// Pay is the checkout, callback and reconciliation contract the Module implements.
type Pay = api.Pay

// Maintenance is the narrow operational surface the scheduler reaches.
type Maintenance = api.Maintenance

// AdminRead is the administrator read model of the payment capability.
type AdminRead = api.AdminRead

// AdminWrite is the administrator write axis: run a reconciliation by hand,
// query one order at the provider, close one unpaid order.
type AdminWrite = api.AdminWrite
