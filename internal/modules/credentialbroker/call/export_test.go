package call

// SetMaxEntries lowers the bound of the cache, so that a test fills it with a few connections.
func (r *Resolver) SetMaxEntries(n int) { r.maxEntries = n }
