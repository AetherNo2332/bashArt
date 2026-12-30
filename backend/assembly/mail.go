package assembly

import (
	"context"
	"net/http"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/mail"
	mailapi "bashart/backend/capability/mail/api"
	mailstore "bashart/backend/capability/mail/store"
	mailsurface "bashart/backend/capability/mail/surface/http"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// Compile-time alignment pins: *mail.Module satisfies both its own public
// contract and identity's narrow Mail port verbatim over foundation/mail.Delivery,
// so there is no adapter between the two capabilities (§3.3 tier ②).
var (
	_ mailapi.Mail     = (*mail.Module)(nil)
	_ identityapi.Mail = (*mail.Module)(nil)
)

// wireMail adapts the delivery-log store, the shared KV lease, the process
// transport and the policy-backed domain whitelist. The whitelist closure is
// the only seam between mail and policysettings: mail asks, policy answers,
// and neither imports the other.
func wireMail(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), policy *policysettings.Module, authorize func(context.Context, *http.Request) (string, error)) (*mail.Module, *mailsurface.Handler, error) {
	if policy == nil {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.mail", "policy module is required for the email domain whitelist")
	}
	store, err := mailstore.New(mailstore.Deps{
		DB:  handle,
		Key: deps.Mail.ConfigKey,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.mail.store", "mail store wiring failed", err)
	}
	module, err := mail.New(mailapi.Deps{
		Store:         store,
		Lease:         mailLease{kv: deps.KV},
		SenderFactory: deps.Mail.SenderFactory,
		Whitelist: func(ctx context.Context) ([]string, error) {
			return policy.List(ctx, policysettingsapi.KeyEmailDomainWhitelist)
		},
		Now:   now,
		NewID: newID,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.mail", "mail module wiring failed", err)
	}
	if err := seedMailBootstrap(store, module, deps.Mail.Bootstrap); err != nil {
		return nil, nil, err
	}
	handler, err := mailsurface.New(mailsurface.Deps{Ports: module, Authorize: authorize, Now: now})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.mail.http", "mail http surface wiring failed", err)
	}
	return module, handler, nil
}

// seedMailBootstrap writes the env-provided SMTP default into mail_config only
// when no row exists yet. It runs through the capability's own admin-config
// write so validation, revision=1 and password sealing are the same path the
// admin panel uses. A read or write failure stops wiring; an existing row is
// left untouched (the admin-managed config is the source of truth).
func seedMailBootstrap(store mailapi.Store, module *mail.Module, bootstrap *MailBootstrapConfig) error {
	if bootstrap == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, ok, err := store.GetConfig(ctx); err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.mail.bootstrap", "mail bootstrap config read failed", err)
	} else if ok {
		return nil
	}
	_, err := module.UpdateAdminConfig(ctx, "env-bootstrap", mailapi.AdminConfigRequest{
		Enabled:    true,
		Host:       bootstrap.Host,
		Port:       bootstrap.Port,
		Username:   bootstrap.Username,
		Password:   bootstrap.Password,
		Encryption: "starttls",
		FromEmail:  bootstrap.From,
	})
	if err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.mail.bootstrap", "mail bootstrap config seed failed", err)
	}
	return nil
}

// mailLease adapts the shared KV lease to capability/mail's retention port:
// several instances may run the sweep, exactly one holds the key and deletes.
type mailLease struct{ kv KV }

func (l mailLease) TryAcquire(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	return l.kv.Lease(ctx, key, ttl)
}
