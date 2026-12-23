package telemetry

import "time"

// AttrRecognizerOutcome is how a request to the recognizer ended.
const AttrRecognizerOutcome = "pandokos.recognizer.outcome"

// RecognizerOutcomes are the values of pandokos.recognizer.outcome. Not filled yet.
var RecognizerOutcomes []string

// RecognizerStats is the recognizer (M90). Nothing in it names an address or a model.
type RecognizerStats struct {
	Up bool // the last probe passed
}

// ObserveRecognizerRequest counts a request to the recognizer and records its time (M91 and M92). Not
// implemented.
func (m *Metrics) ObserveRecognizerRequest(string, time.Duration) {}
