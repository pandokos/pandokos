package scope

// Kind is the kind of a value.
type Kind string

// The kinds.
const (
	KindName             Kind = "name"
	KindPhone            Kind = "phone"
	KindEmail            Kind = "email"
	KindTaxCode          Kind = "tax_code"
	KindIBAN             Kind = "iban"
	KindCard             Kind = "card"
	KindVAT              Kind = "vat"
	KindAddress          Kind = "address"
	KindOther            Kind = "other"
	KindText             Kind = "text"
	KindPlace            Kind = "place"
	KindBankAccount      Kind = "bank_account"
	KindIdentityDocument Kind = "identity_document"
	KindIDCode           Kind = "id_code"
	KindDate             Kind = "date"
	KindOrganization     Kind = "organization"
	KindAccount          Kind = "account"
	KindSecret           Kind = "secret"
	KindNetworkAddress   Kind = "network_address"
	KindURL              Kind = "url"
	KindCoordinates      Kind = "coordinates"
	KindVehicle          Kind = "vehicle"
)
