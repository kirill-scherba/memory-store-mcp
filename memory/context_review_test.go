// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

var timeFixed = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

// The fixes from the Colleague review of the shared memory (24.12.2026).

func TestContextShowsKeyAndAuthor(t *testing.T) {
	store := newTestStorage(t)
	if _, err := store.Save("memory/agent/colleague/events/test", &MemoryValue{
		Content: "the doorbell in Slack", Author: "colleague", Timestamp: "2026-12-24T10:00:00Z",
	}, "the doorbell in Slack", false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save("memory/auto/2026-07-05/x", &MemoryValue{
		Content: "the doorbell in Slack fixed Alice", Timestamp: "2026-07-05T10:00:00Z",
	}, "the doorbell in Slack fixed Alice", false); err != nil {
		t.Fatal(err)
	}

	text, err := store.GetContextForInjectionWith("the doorbell in Slack", 5, ContextOptions{
		IncludeGoals: false, MaxChars: 12000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "key=memory/agent/colleague/events/test author=colleague") {
		t.Fatalf("own record shows no key/author:\n%s", text)
	}
	if !strings.Contains(text, "key=memory/auto/2026-07-05/x author=unknown") {
		t.Fatalf("old record is not shown as unknown author:\n%s", text)
	}
}

func TestSearchReturnsAuthor(t *testing.T) {
	store := newTestStorage(t)
	if _, err := store.Save("memory/agent/colleague/events/s", &MemoryValue{
		Content: "slack wake signal", Author: "colleague", Timestamp: "2026-12-24T10:00:00Z",
	}, "slack wake signal", false); err != nil {
		t.Fatal(err)
	}
	tool := memorySearchTool(store)
	res, err := tool.Handler(context.Background(), newToolRequest(map[string]interface{}{
		"query": "slack wake signal", "limit": 3,
	}))
	if err != nil {
		t.Fatal(err)
	}
	out := res.Content[0].(mcp.TextContent).Text
	if !strings.Contains(out, `"author": "colleague"`) {
		t.Fatalf("memory_search result has no author:\n%s", out)
	}
}

func TestContextGoalsAreShortAndLimited(t *testing.T) {
	store := newTestStorage(t)
	long := strings.Repeat("очень длинное описание цели ", 500)
	for i := 0; i < 4; i++ {
		if _, err := store.CreateGoal("goal", long, "", 5, nil); err != nil {
			t.Fatal(err)
		}
	}

	text, err := store.GetContextForInjectionWith("anything", 1, ContextOptions{
		IncludeGoals: true, GoalsLimit: 2, MaxChars: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "очень длинное описание") {
		t.Fatal("goal description dumped into context")
	}
	if n := strings.Count(text, "- goal/"); n != 2 {
		t.Fatalf("goals listed = %d, want 2:\n%s", n, text)
	}
	if !strings.Contains(text, "full list with memory_goal_list") {
		t.Fatalf("no note about the omitted goals:\n%s", text)
	}

	short, err := store.GetContextForInjectionWith("anything", 1, ContextOptions{
		IncludeGoals: false, MaxChars: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(short, "Active goals") {
		t.Fatalf("include_goals=false still renders goals:\n%s", short)
	}
}

func TestContextMaxCharsKeepsWholeEntries(t *testing.T) {
	store := newTestStorage(t)
	for i := 0; i < 5; i++ {
		if _, err := store.Save("memory/test/long-"+string(rune('a'+i)), &MemoryValue{
			Content: "длинный текст про горы и поход " + strings.Repeat("абв ", 40),
			Author:  "baron", Timestamp: "2026-12-24T10:00:00Z",
		}, "поход в горы", false); err != nil {
			t.Fatal(err)
		}
	}
	text, err := store.GetContextForInjectionWith("поход в горы", 5, ContextOptions{
		IncludeGoals: false, MaxChars: 1500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(text) > 1500+200 { // budget plus the truncated note
		t.Fatalf("answer length %d over budget:\n%s", len(text), text)
	}
	if !strings.Contains(text, "truncated:") {
		t.Fatalf("no truncation note:\n%s", text)
	}
	if strings.Count(text, "key=memory/test/long-") == 0 {
		t.Fatalf("no whole entries left:\n%s", text)
	}
}

func TestExtractionPromptCarriesCurrentDate(t *testing.T) {
	prompt := extractSystemPromptFor(timeFixed)
	if !strings.Contains(prompt, "The current date is 2026-12-24.") {
		t.Fatalf("prompt has no current date:\n%.200s", prompt)
	}
	if !strings.Contains(prompt, "without a year") {
		t.Fatal("prompt has no rule for a date without a year")
	}
}
