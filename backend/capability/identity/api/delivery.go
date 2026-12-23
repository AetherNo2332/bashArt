// axis: identity.api.delivery | root: Delivery

package api

import (
	mailmodel "bashart/backend/foundation/mail"
)

// Delivery is one outbound verification message (email or SMS). It is the
// business-neutral envelope aliased from foundation/mail, so capability/mail's
// contract and this consumer port name the same type while identity stays
// free of a mail/api import (G2).
type Delivery = mailmodel.Delivery
