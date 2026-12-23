// Package rules corrects the answer of the recognizer for one text with rules and with the lists of the package
// names: particles and apostrophes of surnames, titles that announce a name, streets with number, staircase,
// postcode and town, words the lists know, and no name in a word that holds a digit.
//
// The behaviour is that of rules.find of experiments/pseudonymization, word for word, with its thresholds; the
// tests compare the two on recorded answers. Where the prototype leans on how Python treats a character, this
// package does the same and says so.
//
// The time taken grows linearly with the text.
package rules
