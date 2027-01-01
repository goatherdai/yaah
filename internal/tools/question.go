package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

// QuestionEntry is one question to ask the user. The shape lives in
// toolcontract so the control plane can name it without importing the tool
// surface; the alias keeps the tools-side spelling that handlers use.
type QuestionEntry = toolcontract.QuestionEntry

// QuestionOption is a single choice in a question; see QuestionEntry.
type QuestionOption = toolcontract.QuestionOption

// QuestionHandler receives questions and returns answers. If nil, the
// default stdin/stderr handler is used.
type QuestionHandler func(ctx context.Context, questions []QuestionEntry) []string

// QuestionTool asks the user structured questions with multiple-choice options.
type QuestionTool struct {
	handler QuestionHandler
}

// SetHandler installs the question answerer. It is the wiring seam the
// ACP/TUI/web surfaces use to replace the default stdin/stderr handler;
// a nil handler means the default is used.
func (t *QuestionTool) SetHandler(h QuestionHandler) { t.handler = h }

// Handler returns the installed answerer, or nil when none was set (in
// which case Execute uses the default stdin/stderr handler).
func (t *QuestionTool) Handler() QuestionHandler { return t.handler }

// QuestionHandlerSetter is the seam a tool registry exposes for installing a
// question answerer; QuestionTool implements it. The ACP server asserts to
// this interface rather than downcasting to *QuestionTool.
type QuestionHandlerSetter interface {
	SetHandler(QuestionHandler)
}

func (t *QuestionTool) Name() string { return "question" }
func (t *QuestionTool) Description() string {
	return prompts.ToolDescription("question")
}

func (t *QuestionTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"questions": {
				"type": "array",
				"description": "Array of questions to ask the user",
				"items": {
					"type": "object",
					"properties": {
						"question": {"type": "string", "description": "The question text"},
						"header": {"type": "string", "maxLength": 30, "description": "Short label for the question (max 30 chars)"},
						"options": {
							"type": "array",
							"items": {
								"type": "object",
								"properties": {
									"label": {"type": "string", "description": "Display text for the option"},
									"description": {"type": "string", "description": "Explanation of the choice"}
								},
								"required": ["label", "description"]
							}
						},
						"multiple": {"type": "boolean", "description": "Allow selecting multiple choices (default false)"}
					},
					"required": ["question", "header", "options"]
				}
			}
		},
		"required": ["questions"]
	}`)
}

func (t *QuestionTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		Questions []struct {
			Question string `json:"question"`
			Header   string `json:"header"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
			Multiple bool `json:"multiple"`
		} `json:"questions"`
	}
	if err := StrictToolArgs("question", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if len(params.Questions) == 0 {
		return "", fmt.Errorf("question: at least one question is required")
	}

	entries := make([]QuestionEntry, len(params.Questions))
	for i, q := range params.Questions {
		if n := len([]rune(q.Header)); n > 30 {
			return "", fmt.Errorf("question: header %q is %d characters; the maximum is 30", q.Header, n)
		}
		opts := make([]QuestionOption, len(q.Options))
		for j, o := range q.Options {
			opts[j] = QuestionOption{Label: o.Label, Description: o.Description}
		}
		entries[i] = QuestionEntry{
			Question: q.Question,
			Header:   q.Header,
			Options:  opts,
			Multiple: q.Multiple,
		}
	}

	var answers []string
	if t.handler != nil {
		answers = t.handler(ctx, entries)
	} else {
		answers = defaultQuestionHandler(entries)
	}

	// A shorter answer list means the input ended (EOF, closed stdin, a
	// cancelled prompt, a pipe that ran dry) before the remaining questions
	// reached a human. Reporting that as a successful call let the model
	// proceed on a guess, so name the questions that were never answered.
	if len(answers) < len(entries) {
		var missing []string
		for _, e := range entries[len(answers):] {
			missing = append(missing, e.Header)
		}
		return "", fmt.Errorf("question: %d of %d question(s) unanswered (%s); the input ended before a human answered",
			len(entries)-len(answers), len(entries), strings.Join(missing, ", "))
	}

	return strings.Join(answers, "\n"), nil
}

func defaultQuestionHandler(entries []QuestionEntry) []string {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var answers []string

	for i, q := range entries {
		if i > 0 {
			fmt.Fprintln(os.Stderr)
		}
		fmt.Fprintf(os.Stderr, "\n═══ %s ═══\n", q.Header)
		fmt.Fprintf(os.Stderr, "%s\n\n", q.Question)

		for j, opt := range q.Options {
			fmt.Fprintf(os.Stderr, "  [%d] %s — %s\n", j+1, opt.Label, opt.Description)
		}

		plural := ""
		if q.Multiple {
			plural = "s"
		}
		fmt.Fprintf(os.Stderr, "\n→ Enter choice%s (number%s", plural, plural)
		if q.Multiple {
			fmt.Fprintf(os.Stderr, ", comma-separated")
		}
		fmt.Fprintf(os.Stderr, "): ")
		os.Stderr.Sync()

		if !scanner.Scan() {
			break
		}

		input := strings.TrimSpace(scanner.Text())
		if input == "" && len(q.Options) > 0 {
			input = "1"
		}
		answers = append(answers, fmt.Sprintf("%s: %s", q.Header, input))
	}

	fmt.Fprintln(os.Stderr)
	return answers
}
