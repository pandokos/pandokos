# The final set and the check of the corpus

Two tasks of section 7.1 of the design of sprint 16.1. **Both were done inside the project by an automated
process, and no person checked them.**

## How they were kept apart from the rules

Both were done in a working context of their own, under the instruction not to open, and without opening,
`rules.py`, `words.py`, `holdout.py`, the Go rules, the lists of names or the tuning and holdout files; the
check read only its sample. The files were committed before anything was measured on them and have not been changed
since. The separation is one of context, not of people: it does not make the set independent of the project.

The generator of the final and long sets (`go run ./test/recognizer/gen final`, `long`) was written apart from these two
tasks. It takes the styles and the shares of the forms of a name from the generator of the prototype's corpus; the
numbers and postcodes of its addresses are its own.

## The material of the final set

`../final/material.json`: first names, surnames, streets and towns, sentences with places for them, and long texts,
everything invented, written as people type in a chat.

## The check of the sample

`sample.tsv`: 300 messages, everything in them invented, 100 from each of the tuning, test and holdout halves of the corpus, with the values marked
in each. Every line was judged on its own, automatically, and given one verdict:

- `wrong`: a value is marked badly or missed, so that the line would count badly in a figure;
- `unnatural`: the marks are right, but nobody would write the message;
- `ok`: neither.

The result: 289 `ok`, 10 `unnatural`, 1 `wrong`. The wrong line is `holdout-0719`, where one person, a surname followed
by a first name, is marked as two values. A recognizer that covers both parts is counted as having found two names
instead of one, and one that covers only one part as having found one of two. Its effect on the figures of the names is
at most one or two names of 1,282. One line of 100 does not measure how many such lines the whole holdout has.
