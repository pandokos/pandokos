package limits

import "testing"

// TestSharedProperties is T-1161: every property test of Memory, with the same seeds, schedules and
// assertions, against Shared. The test functions are the ones the Memory tests call; only the factory
// differs (T-R105 reads these files for a branch on the store and finds none).
func TestSharedProperties(t *testing.T) {
	t.Parallel()
	n := sharedSchedules()
	t.Run("PropertyRequests", func(t *testing.T) { propertyRequests(t, sharedFactory, n) })
	t.Run("PropertyTokens", func(t *testing.T) { propertyTokens(t, sharedFactory, n) })
	t.Run("PropertyConservation", func(t *testing.T) { propertyConservation(t, sharedFactory, n) })
	t.Run("MemoryRace", func(t *testing.T) { storeRace(t, sharedFactory, sharedRaceOps()) })
	t.Run("PropertyPeriods", func(t *testing.T) { propertyPeriods(t, sharedFactory, max(1, n/10)) })
	t.Run("PropertyReconcile", func(t *testing.T) { propertyReconcile(t, sharedFactory, max(2, n/20)) })
	t.Run("CurrencyChangeNeverFrees", func(t *testing.T) { currencyChangeNeverFrees(t, sharedFactory, max(1, n/40)) })
	t.Run("ZoneChangeNeverFrees", func(t *testing.T) { zoneChangeNeverFrees(t, sharedFactory, max(1, n/40)) })
}

// TestPropertySplit is T-1240: the property schedules of 8.1 with the store pair of sprint 8.2, a gateway with
// Remote and a worker with LoadServer: the same test functions, one more factory.
func TestPropertySplit(t *testing.T) {
	t.Parallel()
	n := sharedSchedules()
	t.Run("PropertyRequests", func(t *testing.T) { propertyRequests(t, splitFactory, n) })
	t.Run("PropertyTokens", func(t *testing.T) { propertyTokens(t, splitFactory, n) })
	t.Run("PropertyConservation", func(t *testing.T) { propertyConservation(t, splitFactory, n) })
	t.Run("MemoryRace", func(t *testing.T) { storeRace(t, splitFactory, sharedRaceOps()) })
	t.Run("PropertyPeriods", func(t *testing.T) { propertyPeriods(t, splitFactory, max(1, n/10)) })
	t.Run("PropertyReconcile", func(t *testing.T) { propertyReconcile(t, splitFactory, max(2, n/20)) })
	t.Run("CurrencyChangeNeverFrees", func(t *testing.T) { currencyChangeNeverFrees(t, splitFactory, max(1, n/40)) })
	t.Run("ZoneChangeNeverFrees", func(t *testing.T) { zoneChangeNeverFrees(t, splitFactory, max(1, n/40)) })
}
