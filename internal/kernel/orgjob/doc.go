// Package orgjob is the job of the worker role that keeps organizations in order (sprint 13.1, section 5.9): it
// adopts the tenants that have no organization, applies the audit retention to the log of each organization and
// completes the deletion of the organizations that are being deleted.
package orgjob
