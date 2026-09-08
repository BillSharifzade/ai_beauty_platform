package planner

// WrittenInTajik reports whether a buyer wrote in Tajik.
//
// The test itself lives in gift.go, where it was needed first: a gift note is
// generated rather than planned, so it is the one reply the planner writes in
// Go and therefore the one that has to know the language itself.
//
// It is exported here rather than moved, because it is no longer only the
// gift note's business. The catalogue now carries Tajik names, and the
// consultation has to decide which of the two names for a product to put in
// front of somebody — which is the same question, asked about the same
// sentence, and answering it twice with two copies of the alphabet is how the
// two answers eventually disagree.
func WrittenInTajik(text string) bool { return writtenInTajik(text) }
