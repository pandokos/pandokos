// Package psgateway protects a call of the inference gateway: it applies the policy of the account, replaces the
// values of the request with tokens and puts them back into the answer. It has types of its own for a call and a
// text and imports nothing of the gateway: cmd/pandokos joins the two
// (planning/epics/16-pseudonymization/16.4-inside-the-gateway/sprint.md).
package psgateway
