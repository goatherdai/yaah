package toolcontract

// QuestionEntry and QuestionOption are the question tool's decoded input,
// before a surface maps it onto its own prompt message. They live in this
// neutral vocabulary because the control plane must not import the built-in
// tool surface and the tool surface must not import the control plane: both
// sides already depend on toolcontract, so the shared input shape sits here
// and neither side gains an edge over the other (yaah-jft9).

// QuestionEntry is one question the question tool puts to the user: the
// tool's decoded input, before a surface maps it onto its own prompt message.
type QuestionEntry struct {
	Question string
	Header   string
	Options  []QuestionOption
	Multiple bool
}

// QuestionOption is a single choice in a question.
type QuestionOption struct {
	Label       string
	Description string
}
