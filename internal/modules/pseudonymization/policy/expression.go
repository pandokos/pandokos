package policy

import (
	"errors"
	"fmt"
	"regexp/syntax"
)

// The bounds of custom patterns (sprint 16.3 design §6.8).
const (
	MaxExpressionBytes    = 256
	MaxInstructions       = 200 // of one expression
	MaxPolicyInstructions = 400 // of the expressions of a policy together
	MaxMatch              = 64  // characters; 256 bytes at most, the limit of a labelled value
	MinMatch              = 3
)

// valueGroup is the name of the group that says which part of a match is the value.
const valueGroup = "value"

// The sentences of the refusals of an expression. None repeats it: it may hold a value.
const (
	tooLong          = "is longer than 256 bytes"
	notValid         = "is not a valid expression"
	tooLarge         = "is too large when compiled"
	tooLargeTogether = "are too large together when compiled"
	unbounded        = "can match a text of any length: give every repetition an upper bound"
	matchesTooMuch   = "can match more than 64 characters"
	matchesTooLittle = "can match fewer than 3 characters"
	groupNotAlways   = "the group value must be in every match, once"
)

// endless is the length of what has no upper bound; every length above it is it.
const endless = 1 << 20

// measure gives the instructions of an expression, or the first bound it breaks. The work is bounded: the parser of
// the standard library refuses what would expand without limit.
func measure(expression string) (instructions int, fault string) {
	if len(expression) > MaxExpressionBytes {
		return 0, tooLong
	}
	tree, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		var e *syntax.Error
		if errors.As(err, &e) && e.Code == syntax.ErrLarge {
			return 0, tooLarge
		}
		return 0, notValid
	}
	// The lengths and the group are read before Simplify, which rewrites repetitions.
	shortest, longest := lengths(tree)
	groups, value := valueGroups(tree)
	program, err := syntax.Compile(tree.Simplify())
	switch {
	case err != nil:
		return 0, notValid
	case len(program.Inst) > MaxInstructions:
		return 0, tooLarge
	case longest >= endless:
		return 0, unbounded
	case longest > MaxMatch:
		return 0, matchesTooMuch
	case shortest < MinMatch:
		return 0, matchesTooLittle
	case groups > 1 || groups == 1 && value == nil:
		return 0, groupNotAlways
	case value != nil:
		if n, _ := lengths(value); n < MinMatch {
			return 0, matchesTooLittle
		}
	}
	return len(program.Inst), ""
}

// lengths gives the shortest and the longest match of a parsed expression, in characters.
func lengths(re *syntax.Regexp) (shortest, longest int) {
	switch re.Op {
	case syntax.OpLiteral:
		return len(re.Rune), len(re.Rune)
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return 1, 1
	case syntax.OpCapture:
		return lengths(re.Sub[0])
	case syntax.OpStar:
		return 0, endless
	case syntax.OpPlus:
		shortest, _ = lengths(re.Sub[0])
		return shortest, endless
	case syntax.OpQuest:
		_, longest = lengths(re.Sub[0])
		return 0, longest
	case syntax.OpRepeat:
		low, high := lengths(re.Sub[0])
		shortest = min(low*re.Min, endless)
		if re.Max < 0 {
			return shortest, endless
		}
		return shortest, min(high*re.Max, endless)
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			low, high := lengths(sub)
			shortest, longest = min(shortest+low, endless), min(longest+high, endless)
		}
		return shortest, longest
	case syntax.OpAlternate:
		shortest = endless
		for _, sub := range re.Sub {
			low, high := lengths(sub)
			shortest, longest = min(shortest, low), max(longest, high)
		}
		return shortest, longest
	}
	return 0, 0 // the empty match, the anchors and what matches nothing
}

// valueGroups counts the groups named value, and gives the one that every match passes through once: reached from
// the root through concatenations and captures alone. Under an alternative or a repetition it is not given.
func valueGroups(root *syntax.Regexp) (groups int, inEveryMatch *syntax.Regexp) {
	var walk func(re *syntax.Regexp, always bool)
	walk = func(re *syntax.Regexp, always bool) {
		if re.Op == syntax.OpCapture && re.Name == valueGroup {
			groups++
			if always {
				inEveryMatch = re
			}
		}
		always = always && (re.Op == syntax.OpCapture || re.Op == syntax.OpConcat)
		for _, sub := range re.Sub {
			walk(sub, always)
		}
	}
	walk(root, true)
	return groups, inEveryMatch
}

// patternError is an expression that does not compile: its place and a fixed sentence, never its text.
func patternError(i int, fault string) error { return fmt.Errorf("policy: pattern %d: %s", i, fault) }
