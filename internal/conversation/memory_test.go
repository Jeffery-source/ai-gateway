package conversation

import (
	"errors"
	"sync"
	"testing"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/utils"
)

func TestMemoryStoreCreateAndGet(t *testing.T) {
	store := NewMemoryStore()

	conversation, err := store.Create("qwen3")
	if err != nil {
		t.Fatalf("create conversation failed: %v", err)
	}

	if conversation.ID == "" {
		t.Fatal("conversation ID is empty")
	}

	if conversation.Model != "qwen3" {
		t.Fatalf(
			"expected model qwen3, got %s",
			conversation.Model,
		)
	}

	got, err := store.Get(conversation.ID)
	if err != nil {
		t.Fatalf("get conversation failed: %v", err)
	}

	if got.ID != conversation.ID {
		t.Fatalf(
			"expected ID %s, got %s",
			conversation.ID,
			got.ID,
		)
	}
}

func TestMemoryStoreAppendMessages(t *testing.T) {
	store := NewMemoryStore()

	conversation, err := store.Create("qwen3")
	if err != nil {
		t.Fatalf("create conversation failed: %v", err)
	}

	err = store.AppendMessages(
		conversation.ID,
		0,
		[]chat.Message{{
			Role:    "user",
			Content: utils.StringPtr("你好"),
		}},
	)

	if err != nil {
		t.Fatalf("add message failed: %v", err)
	}

	got, err := store.Get(conversation.ID)
	if err != nil {
		t.Fatalf("get conversation failed: %v", err)
	}

	if len(got.Messages) != 1 {
		t.Fatalf(
			"expected 1 message, got %d",
			len(got.Messages),
		)
	}

	if got.Messages[0].Role != "user" {
		t.Fatalf(
			"expected role user, got %s",
			got.Messages[0].Role,
		)
	}

	if utils.StringValue(got.Messages[0].Content) != "你好" {
		t.Fatalf(
			"expected content 你好, got %s",
			utils.StringValue(got.Messages[0].Content),
		)
	}
}

func TestMemoryStoreGetNotFound(t *testing.T) {
	store := NewMemoryStore()

	_, err := store.Get("conv_not_found")

	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestMemoryStoreMultipleMessages(t *testing.T) {
	store := NewMemoryStore()

	conversation, err := store.Create("qwen3")
	if err != nil {
		t.Fatalf("create conversation failed: %v", err)
	}

	messages := []chat.Message{
		{
			Role:    "user",
			Content: utils.StringPtr("我叫张三"),
		},
		{
			Role:    "assistant",
			Content: utils.StringPtr("你好，张三"),
		},
		{
			Role:    "user",
			Content: utils.StringPtr("我叫什么？"),
		},
		{
			Role:    "assistant",
			Content: utils.StringPtr("你叫张三"),
		},
	}

	if err := store.AppendMessages(conversation.ID, 0, messages); err != nil {
		t.Fatalf("append messages: %v", err)
	}

	got, err := store.Get(conversation.ID)
	if err != nil {
		t.Fatalf("get conversation failed: %v", err)
	}

	if len(got.Messages) != 4 {
		t.Fatalf(
			"expected 4 messages, got %d",
			len(got.Messages),
		)
	}

	for i, expected := range messages {
		actual := got.Messages[i]

		if actual.Role != expected.Role {
			t.Fatalf(
				"message %d role: expected %s, got %s",
				i,
				expected.Role,
				actual.Role,
			)
		}

		if utils.StringValue(actual.Content) != utils.StringValue(expected.Content) {
			t.Fatalf(
				"message %d content: expected %s, got %s",
				i,
				utils.StringValue(expected.Content),
				utils.StringValue(actual.Content),
			)
		}
	}
}

func TestMemoryStoreSnapshotsAndConcurrentTurns(t *testing.T) {
	store := NewMemoryStore()
	created, err := store.Create("test")
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID
	created.Model = "modified"

	messages := []chat.Message{
		{Role: "user", Content: utils.StringPtr("original")},
		{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: "call_1"}}},
	}
	results := make(chan error, 2)
	var writers sync.WaitGroup
	for range 2 {
		writers.Go(func() {
			results <- store.AppendMessages(id, 0, messages)
		})
	}
	writers.Wait()
	close(results)

	var successes, conflicts int
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrConflict):
			conflicts++
		default:
			t.Fatalf("append: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("got %d successes and %d conflicts, want one of each", successes, conflicts)
	}
	*messages[0].Content = "modified"
	messages[1].ToolCalls[0].ID = "modified"

	snapshot, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Model != "test" || len(snapshot.Messages) != 2 {
		t.Fatalf("unexpected conversation: %+v", snapshot)
	}
	*snapshot.Messages[0].Content = "modified again"
	snapshot.Messages[1].ToolCalls[0].ID = "modified again"

	snapshot, err = store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if utils.StringValue(snapshot.Messages[0].Content) != "original" || snapshot.Messages[1].ToolCalls[0].ID != "call_1" {
		t.Fatalf("unexpected stored messages: %+v", snapshot.Messages)
	}
}
