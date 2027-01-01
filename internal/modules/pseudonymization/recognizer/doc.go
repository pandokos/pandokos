// Package recognizer is the client of the recognizer, the separate process that finds personal data in a text:
// the types of its contract, the calls and their errors. Analyze and Info speak
// version 1; Ask and ReadCatalogue speak version 2.
//
// The client keeps no text, and nothing of a request or of an answer body is in its errors or in its lines.
package recognizer
