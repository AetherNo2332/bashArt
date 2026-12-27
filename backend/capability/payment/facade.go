package payment

import "bashart/backend/capability/payment/api"

// Pay is the checkout, callback and reconciliation contract the Module implements.
type Pay = api.Pay

// Maintenance is the narrow operational surface the scheduler reaches.
type Maintenance = api.Maintenance

// PaymentAdminRead is the administrator read model of the payment capability.
type PaymentAdminRead = api.PaymentAdminRead

// AdminWrite is the administrator write axis: run a reconciliation by hand,
// query one order at the provider, close one unpaid order.
type AdminWrite = api.AdminWrite

// AdminChannelRead is the channel-configuration read axis: the manifest-derived
// catalog, masked current configurations and the singleton settings.
type AdminChannelRead = api.AdminChannelRead

// AdminChannelWrite is the channel-configuration write axis: save a config
// version, flip enabled, probe wiring and update the settings.
type AdminChannelWrite = api.AdminChannelWrite

// AdminProductWrite is the administrator top-up product write axis.
type AdminProductWrite = api.AdminProductWrite
