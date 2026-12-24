// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Extracted fact
// ---------------------------------------------------------------------------

// ExtractedFact is a single fact extracted from conversation text.
type ExtractedFact struct {
	Content string   `json:"content"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags,omitempty"`
}

// GraphTriple is a relation between two named entities, extracted from the same
// text and in the same LLM call as the facts.
type GraphTriple struct {
	From     string `json:"from"`
	Relation string `json:"relation"`
	To       string `json:"to"`
	Date     string `json:"date,omitempty"`
}

// ExtractResult is the outcome of one extraction.
type ExtractResult struct {
	Facts   []ExtractedFact `json:"facts"`
	Triples []GraphTriple   `json:"triples"`
}

// relationMenu renders the closed relation vocabulary for the extraction prompt.
//
// It is generated rather than hand-written so the prompt and the vocabulary
// cannot drift apart: a relation added to the vocabulary appears in the prompt,
// one removed disappears. The previous prompt listed examples with a trailing
// "...", which is an invitation to invent verbs, and the graph collected the
// result — a tail of one-off relations (путает_имя, проводил_в_аэропорт,
// может_получить_письмо) that can never be queried, only accumulated.
//
// Document relations are left out: the extractor records facts about the world,
// while "рассказ_о" and "иллюстрация" describe the archive.
func relationMenu() string {
	var lines []string
	for _, spec := range relationVocabulary {
		if spec.Document {
			continue
		}
		from, to := "any", "any"
		if len(spec.From) > 0 {
			from = strings.Join(spec.From, "|")
		}
		if len(spec.To) > 0 {
			to = strings.Join(spec.To, "|")
		}
		lines = append(lines, fmt.Sprintf("     %s  (%s -> %s)", spec.Name, from, to))
	}
	return strings.Join(lines, "\n")
}

// extractSystemPrompt returns the system prompt for the extraction LLM call.
func extractSystemPrompt() string {
	return extractSystemPromptFor(time.Now())
}

// extractSystemPromptFor is the extraction prompt with the current date spelled
// out. The date matters: asked for a relation date from "24 декабря" with no
// year, the model used to invent a year (2025-12-24) while the event was of 2026
// (24.12.2026, found by the Colleague review of the shared memory).
func extractSystemPromptFor(now time.Time) string {
	return `You are a fact extraction system. The current date is ` +
		now.UTC().Format("2006-01-02") + `. Given a conversation text, extract important facts, decisions, intentions, key information — and the relations between the entities named in the text.

Return a JSON object with exactly two keys:

1. "facts" — an array of fact objects:
   - content: the full original text of the fact
   - summary: a one-line summary (max 100 chars)
   - tags: 2-5 relevant tags

2. "triples" — relations between two entities that are BOTH named in the text.
   An EMPTY ARRAY is the normal answer: most text states no relation from this
   list. A triple is the exception, not the goal.

   - from: source entity
   - relation: must be copied EXACTLY from this list, in Russian, character for
     character. Never translate it, never invent one, never use a synonym. If
     nothing in the list matches what the text states, omit the triple.
     The arrow shows the entity types the relation connects.
` + relationMenu() + `
   - to: target entity
   - date: YYYY-MM-DD when the text states a date, otherwise "". When the text
     names a day and month without a year, take the most recent such day
     relative to the current date: the current year if that day is not in the
     future, otherwise the previous year. Never invent a different year.

Only emit a triple when both entities really appear in the text. Never invent entities. If there are no relations, return an empty array.

Return ONLY the JSON object, nothing else. Example:
{"facts":[{"content":"Using Go 1.26 for the project","summary":"Tech stack: Go 1.26","tags":["go","tech-stack"]}],"triples":[{"from":"Кирилл","relation":"был_в","to":"Сварня","date":"2026-09-13"}]}`
}

// Patterns for the malformed JSON small models produce. Order matters: the "="
// patterns run before the comma pattern so a repaired value is not re-matched.
var (
	// Trailing comma before a closing bracket: [1,2,] -> [1,2]
	trailingComma = regexp.MustCompile(`,\s*([}\]])`)
	// "key="value"  ->  "key":"value"
	equalsQuoted = regexp.MustCompile(`"(description|title|type|summary|content)="([^"]*)"`)
	// "key=plain,   ->  "key":"plain",
	equalsBare = regexp.MustCompile(`"(description|title|type|summary|content)=([^",}\]]+)`)
	// "value,"key":  ->  "value","key":   (the comma slipped inside the string).
	// The leading ([:,]) anchors the match to the opening quote of a value:
	// without it the pattern matches the closing quote of the previous value
	// and inserts an empty string into well-formed JSON.
	commaInString = regexp.MustCompile(`([:,])"([^"]*),"(description|title|type|summary|content|priority)"`)
)

// repairJSONStrings walks the text as a JSON token stream and fixes the ways
// small models break string quoting. It replaces a chain of separate regex
// patches, because the failures are not independent: one slipped quote makes
// the model over-escape everything after it, and patching the first defect in
// isolation only moves the parse error further down.
//
// Inside a string, a backslash escapes the next character. A model may put a
// backslash before a quote that is really the end of the string:
//
//	"date": "2026-08-14\"
//
// The quote closes the string when the next non-space character is a JSON
// delimiter, so the backslash is dropped and the string closes. The same test
// identifies an unescaped quote inside a string — "внедрение "smart search" в"
// — which is escaped instead.
//
// Outside a string a backslash is never valid, so it is dropped. That is what
// recovers an output the model over-escaped: after the first slipped quote it
// escapes every following quote, and those become plain delimiters again.
func repairJSONStrings(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)

	inString := false
	for i := 0; i < len(s); i++ {
		c := s[i]

		if c == '\\' && inString && i+1 < len(s) {
			next := s[i+1]
			if next != '"' {
				// An ordinary escape sequence (\n, \t, \\, \u...): keep it.
				b.WriteByte(c)
				b.WriteByte(next)
				i++
				continue
			}
			// A backslash before a quote: does the quote close the string?
			if quoteClosesString(s, i+1) {
				b.WriteByte('"')
				inString = false
			} else {
				b.WriteString(`\"`)
			}
			i++
			continue
		}

		// A backslash outside a string is never valid JSON.
		if c == '\\' && !inString {
			continue
		}

		if c != '"' {
			b.WriteByte(c)
			continue
		}

		if !inString {
			inString = true
			b.WriteByte(c)
			continue
		}

		if quoteClosesString(s, i) {
			inString = false
			b.WriteByte(c)
			continue
		}

		// An unescaped quote inside a string: escape it.
		b.WriteString(`\"`)
	}
	return b.String()
}

// quoteClosesString reports whether the quote at position q ends the string:
// true when the next non-space character is a JSON delimiter.
func quoteClosesString(s string, q int) bool {
	j := q + 1
	for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r' || s[j] == '\n') {
		j++
	}
	if j >= len(s) {
		return true
	}
	switch s[j] {
	case ',', '}', ']', ':':
		return true
	}
	return false
}

// sanitizeLLMJSON repairs what small models emit around otherwise valid JSON:
// Markdown code fences, "key=value" instead of "key":"value", a comma that
// slipped inside a string, and trailing commas before a closing bracket.
//
// Well-formed JSON is left untouched: commaInString is anchored to the opening
// quote of a value (preceded by : or ,), so it cannot match the closing quote of
// the previous value.
func sanitizeLLMJSON(s string) string {
	s = strings.TrimSpace(s)

	// Markdown code fence: ```json ... ```
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}

	// Order matters. commaInString must run before fixUnescapedQuotes: the
	// broken "value,"key" pattern would otherwise be read as an unescaped quote
	// inside a string, swallowing the key into the value.
	s = equalsQuoted.ReplaceAllString(s, `"$1":"$2"`)
	s = equalsBare.ReplaceAllString(s, `"$1":"$2"`)
	s = commaInString.ReplaceAllString(s, `$1"$2","$3"`)
	s = repairJSONStrings(s)
	s = trailingComma.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}

// ExtractFacts uses the LLM to extract structured facts from conversation text.
// Uses the synchronous chat client (ollamaClient, 120s timeout) and is kept
// for backward compatibility and synchronous callers.
func ExtractFacts(text string) (*ExtractResult, error) {
	return extractFactsWithGenerator(text, generateAnswer)
}

// ExtractFactsAsync extracts facts using the background extraction model and
// no-timeout client. Used by AsyncExtractor so that long-running extractions
// are not cut off by the 120s ollamaClient timeout.
func ExtractFactsAsync(text string) (*ExtractResult, error) {
	return extractFactsWithGenerator(text, generateExtractAnswer)
}

// extractFactsWithGenerator performs the extraction using the provided
// generator function.
func extractFactsWithGenerator(text string, generateFn func([]OllamaChatMessage) (string, error)) (*ExtractResult, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}

	msg := []OllamaChatMessage{
		{Role: "system", Content: extractSystemPromptFor(time.Now())},
		{Role: "user", Content: text},
	}

	answer, err := generateFn(msg)
	if err != nil {
		return nil, fmt.Errorf("LLM extract failed: %w", err)
	}

	// Parse the JSON response. The current format is an object with "facts" and
	// "triples"; a bare array of facts (the previous format) is still accepted.
	answer = sanitizeLLMJSON(answer)
	cleaned := answer
	if idx := strings.Index(answer, "{"); idx >= 0 {
		if end := strings.LastIndex(answer, "}"); end > idx {
			cleaned = answer[idx : end+1]
		}
	} else if idx := strings.Index(answer, "["); idx >= 0 {
		if end := strings.LastIndex(answer, "]"); end > idx {
			cleaned = answer[idx : end+1]
		}
	}

	var res ExtractResult
	if err := json.Unmarshal([]byte(cleaned), &res); err == nil &&
		(res.Facts != nil || res.Triples != nil) {
		return &res, nil
	}

	var facts []ExtractedFact
	if err := json.Unmarshal([]byte(cleaned), &facts); err == nil {
		return &ExtractResult{Facts: facts}, nil
	}

	return nil, fmt.Errorf("parse extraction JSON: %s", answer)
}

// ---------------------------------------------------------------------------
// Suggest prompt builder
// ---------------------------------------------------------------------------

// suggestSystemPrompt returns the system prompt for the suggestion LLM call.
// The lang parameter controls the output language ("ru" for Russian, "en" for English).
func suggestSystemPrompt(lang string) string {
	// All the rules live here, in the system prompt, so that truncating the
	// data-only user prompt can never cut them off.
	var additional string
	if lang == "ru" {
		additional = "\n\nLANGUAGE: write BOTH the title and the description in RUSSIAN. Never mix languages."
	}

	return `You are a proactive assistant. You are given the user's recent activity and their active goals. Propose concrete next actions.

RULES:
1. NEVER restate or paraphrase a goal. A suggestion must be a concrete action with a verb and an object — for example "Reply to the investor email from yesterday before 18:00", not "Work on the investor pitch".
2. Ground each suggestion in the recent activity whenever possible: connect what just happened to the goal it affects. That connection is the whole point of this task.
3. If the recent activity relates to no goal, pick the goal with the nearest deadline or the one whose progress has stalled, and state what to do about it today.
4. Never invent facts, events, people, reminders or deadlines that are not in the input.
5. priority is an integer 0-10: 0-3 someday, 4-6 this week, 7-8 today, 9-10 urgent or blocking. Most suggestions belong in 4-7; reserve 9-10 for a real deadline or a blocker.
6. Write the title and the description in the same language, and phrase the suggestion as an action for the user ("Reply to...", "Pay..."), not as a reference to a file or a key.
7. Return at most the requested number of suggestions. Fewer specific ones beat more generic ones.

Return ONLY a JSON array of suggestion objects, each with:
- type: one of "reminder", "followup", "goal_next_step", "insight"
- title: short title (max 60 chars)
- description: brief description (max 200 chars) stating the concrete action
- priority: integer 0-10

Example:
[{"type":"followup","title":"Reply to the investor before 18:00","description":"An investor answered yesterday asking for numbers. Send the one-pager today before the end of the working day.","priority":8}]` + additional
}

// detectLang guesses the language of the given samples by counting Cyrillic and
// Latin letters. Used when the caller does not state a language.
func detectLang(samples ...string) string {
	var cyr, lat int
	for _, s := range samples {
		for _, r := range s {
			switch {
			case r >= 'а' && r <= 'я', r >= 'А' && r <= 'Я', r == 'ё', r == 'Ё':
				cyr++
			case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
				lat++
			}
		}
	}
	if cyr > lat {
		return "ru"
	}
	return "en"
}

// SuggestPrompt bounds the user prompt for the suggest LLM call.
//
// The prompt is data only — the rules live in suggestSystemPrompt — so cutting
// it here can never remove the instructions. Suggest already bounds the data by
// construction (top goals, recent events, truncated contents); this is a final
// safety net.
func SuggestPrompt(context string) string {
	const maxPrompt = 8000
	if len(context) > maxPrompt {
		context = context[:maxPrompt] + "..."
	}
	return context
}

// ---------------------------------------------------------------------------
// Auto-save from conversation
// ---------------------------------------------------------------------------

// ProcessConversation analyses a conversation exchange and queues extraction
// for automatic fact saving. It's called after each user message.
func (s *Storage) ProcessConversation(userMessage, assistantMessage string) error {
	combined := ""
	if userMessage != "" {
		combined += "User: " + userMessage + "\n"
	}
	if assistantMessage != "" {
		combined += "Assistant: " + assistantMessage + "\n"
	}

	if strings.TrimSpace(combined) == "" {
		return nil
	}

	jobID, err := s.SubmitExtractAs(combined, true, DefaultAuthor)
	if err != nil {
		return fmt.Errorf("auto-extract submit failed: %w", err)
	}

	log.Printf("📝 submitted conversation for auto-extraction (job %s)", jobID)
	return nil
}

// ---------------------------------------------------------------------------
// Memory tool helper: get context for injection
// ---------------------------------------------------------------------------

// ContextOptions tunes what memory_get_context renders. The context used to
// dump every active goal with its full description: 50 290 characters of 51 658
// were the goals block, identical in every call (the Colleague review of
// 24.12.2026). Goals are listed short by default; details are a memory_goal_list
// call away.
type ContextOptions struct {
	IncludeGoals bool // render the Active goals section at all
	GoalsLimit   int  // how many goals to list (0 = default)
	MaxChars     int  // whole output budget in characters (0 = no limit)
}

// DefaultContextOptions is what the MCP resource and older callers get: goals
// on, a short list, a bounded answer.
func DefaultContextOptions() ContextOptions {
	return ContextOptions{IncludeGoals: true, GoalsLimit: 5, MaxChars: 12000}
}

// GetContextForInjection retrieves relevant context and formats it for
// injection into the system prompt.
func (s *Storage) GetContextForInjection(query string, limit int) (string, error) {
	return s.GetContextForInjectionWith(query, limit, DefaultContextOptions())
}

// GetContextForInjectionWith is GetContextForInjection with the rendering options.
//
// Each memory entry shows its key and author: a search snippet without them let
// an agent tell someone else's event as its own. A record without an author is
// shown as "unknown", never guessed.
func (s *Storage) GetContextForInjectionWith(query string, limit int, opts ContextOptions) (string, error) {
	ctx, err := s.GetContext(query, limit)
	if err != nil {
		return "", err
	}

	if len(ctx.Memories) == 0 && (!opts.IncludeGoals || len(ctx.Goals) == 0) {
		return "", nil
	}

	header := time.Now().UTC().Format("2006-01-02 15:04:05")
	budget := opts.MaxChars
	used := len(header)
	omitted := 0

	// add appends one block if it fits the budget; whole entries only.
	add := func(block string) bool {
		if budget > 0 && used+len(block)+1 > budget {
			return false
		}
		used += len(block) + 1
		return true
	}
	var parts []string
	appendBlock := func(block string) bool {
		if add(block) {
			parts = append(parts, block)
			return true
		}
		omitted++
		return false
	}

	if len(ctx.Memories) > 0 {
		if appendBlock("=== Relevant memories ===") {
			for i, mem := range ctx.Memories {
				date := mem.CreatedAt
				if len(date) > 10 {
					date = date[:10]
				}
				author := mem.Value.Author
				if author == "" {
					author = "unknown"
				}
				var b strings.Builder
				fmt.Fprintf(&b, "%d. [%s] key=%s author=%s (score: %.2f)\n%s",
					i+1, date, mem.Key, author, mem.Score, mem.Value.Content)
				if mem.Value.Summary != "" {
					fmt.Fprintf(&b, "\n   Summary: %s", mem.Value.Summary)
				}
				if len(mem.Value.Tags) > 0 {
					fmt.Fprintf(&b, "\n   Tags: %s", strings.Join(mem.Value.Tags, ", "))
				}
				if mem.Value.GoalID != "" {
					fmt.Fprintf(&b, "\n   Goal: %s", mem.Value.GoalID)
				}
				if !appendBlock(b.String()) {
					break
				}
			}
		}
	}

	// Graph context: entities mentioned in the query and in the retrieved
	// memories, with their immediate connections. Injected automatically — the
	// graph is useless if the agent has to remember to query it.
	var graphText strings.Builder
	graphText.WriteString(query)
	for _, mem := range ctx.Memories {
		graphText.WriteString(" ")
		graphText.WriteString(mem.Value.Content)
		graphText.WriteString(" ")
		graphText.WriteString(mem.Value.Summary)
		graphText.WriteString(" ")
		graphText.WriteString(strings.Join(mem.Value.Tags, " "))
	}
	if items, err := s.graphContextForText(graphText.String(), graphContextEntities); err == nil {
		if section := formatGraphContext(items); section != "" {
			appendBlock("\n" + section)
		}
	}

	if opts.IncludeGoals && len(ctx.Goals) > 0 {
		gl := opts.GoalsLimit
		if gl <= 0 {
			gl = 5
		}
		if appendBlock("\n=== Active goals ===") {
			shown := 0
			for _, g := range ctx.Goals {
				if shown >= gl {
					break
				}
				line := fmt.Sprintf("- %s | %s | status=%s progress=%d%% priority=%d",
					g.ID, g.Title, g.Status, g.Progress, g.Priority)
				if g.Deadline != "" {
					line += " deadline=" + g.Deadline
				}
				if !appendBlock(line) {
					break
				}
				shown++
			}
			if shown < len(ctx.Goals) {
				appendBlock(fmt.Sprintf("(%d of %d active goals shown; full list with memory_goal_list)",
					shown, len(ctx.Goals)))
			}
		}
	}

	// Upcoming reminders: automatically list all memory/reminder/* entries
	// with a date >= yesterday, so they always appear in context.
	// Uses recursive folder traversal (memory/reminder/YYYY-MM-DD/key).
	const reminderPrefix = "memory/reminder/"
	reminders := s.listReminders(reminderPrefix)
	if len(reminders) > 0 && appendBlock("\n=== Upcoming reminders ===") {
		for _, r := range reminders {
			if !appendBlock(r) {
				break
			}
		}
	}

	if omitted > 0 {
		parts = append(parts, fmt.Sprintf("… truncated: %d block(s) omitted (max_chars=%d)", omitted, budget))
	}

	return header + "\n" + strings.Join(parts, "\n"), nil
}

// listReminders recursively lists reminder keys under the given prefix,
// filters out entries with dates older than yesterday, and returns formatted strings.
func (s *Storage) listReminders(prefix string) []string {
	keys, err := s.List(prefix)
	if err != nil || len(keys) == 0 {
		return nil
	}

	now := time.Now()
	var reminders []string

	for _, key := range keys {
		if strings.HasSuffix(key, "/") {
			// Folder — recurse into it
			reminders = append(reminders, s.listReminders(key)...)
			continue
		}

		mem, err := s.Get(key)
		if err != nil || mem == nil {
			continue
		}

		// Filter by date from key: memory/reminder/YYYY-MM-DD/name
		include := true
		parts := strings.Split(key, "/")
		if len(parts) >= 4 {
			if d, err := time.Parse("2006-01-02", parts[2]); err == nil {
				if d.Before(now.Add(-24 * time.Hour)) {
					include = false
				}
			}
		}

		if !include {
			continue
		}

		reminders = append(reminders, fmt.Sprintf("- [%s] %s", key, mem.Content))
	}

	return reminders
}
