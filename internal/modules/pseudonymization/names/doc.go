// Package names holds the lists of Italian first names, surnames, towns and ordinary words, and the lookups on
// them. The lists are embedded, built on first use and derived from open data: sources.json says from which,
// NOTICE.md under which licences.
//
// The lists are those that knowledge.py of the prototype builds, with three deliberate differences: the
// municipalities come from Wikidata; surnames of more than three words are left out; a source that is not UTF-8
// is read as Latin-1 and no entry holds the replacement character, where the prototype kept names it had damaged.
package names
