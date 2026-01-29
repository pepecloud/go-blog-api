package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pepecloud/go-blog-api/types"
)

func TestMemoryStoreCRUD(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	created, err := s.CreatePost(ctx, types.Post{Title: "t1", Content: "c1", Tags: []string{"go"}, Author: "me"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == "" || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("create filled fields unexpectedly empty")
	}

	got, err := s.GetPost(ctx, 1)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != "t1" {
		t.Fatalf("unexpected title: %s", got.Title)
	}

	updated, err := s.UpdatePost(ctx, 1, types.Post{Title: "t2", Tags: []string{"go", "api"}})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "t2" || len(updated.Tags) != 2 {
		t.Fatalf("unexpected update result: %+v", updated)
	}
	if !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated timestamp not advanced")
	}

	foundID, err := s.FindIDByUUID(ctx, updated.ID)
	if err != nil || foundID != 1 {
		t.Fatalf("FindIDByUUID failed: %v id:%d", err, foundID)
	}

	if err := s.DeletePost(ctx, 1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetPost(ctx, 1); err == nil {
		t.Fatalf("expected not found after delete")
	}
	if err := s.DeletePost(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found on delete")
	}
}

func TestMemoryStoreListAndTag(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	_, _ = s.CreatePost(ctx, types.Post{Title: "new", Content: "c", Tags: []string{"go"}})
	time.Sleep(5 * time.Millisecond)
	_, _ = s.CreatePost(ctx, types.Post{Title: "old", Content: "c", Tags: []string{"api"}})
	time.Sleep(5 * time.Millisecond)
	_, _ = s.CreatePost(ctx, types.Post{Title: "middle", Content: "c", Tags: []string{"go"}})

	all, err := s.ListPosts(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 3 || all[0].Title != "middle" {
		t.Fatalf("list order unexpected: %+v", all)
	}

	filtered, err := s.ListPostsByTag(ctx, "go")
	if err != nil {
		t.Fatalf("tag: %v", err)
	}
	if len(filtered) != 2 || filtered[0].Title != "middle" {
		t.Fatalf("tag filter unexpected: %+v", filtered)
	}

	empty, err := s.ListPostsByTag(ctx, "")
	if err != nil {
		t.Fatalf("empty tag: %v", err)
	}
	if empty != nil {
		t.Fatalf("expected nil for empty tag")
	}
}

func TestMemoryStoreContextCancel(t *testing.T) {
	s := NewMemoryStore()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := s.CreatePost(ctx, types.Post{Title: "x", Content: "y"}); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if _, err := s.GetPost(ctx, 1); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if _, err := s.ListPosts(ctx); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if _, err := s.UpdatePost(ctx, 1, types.Post{}); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if err := s.DeletePost(ctx, 1); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if _, err := s.FindIDByUUID(ctx, "x"); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if _, err := s.ListPostsByTag(ctx, "go"); err == nil {
		t.Fatalf("expected canceled context error")
	}
}

func TestMemoryStoreNotFoundAndUpdateBranches(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	if _, err := s.FindIDByUUID(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found uuid")
	}
	if _, err := s.UpdatePost(ctx, 5, types.Post{Author: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found update")
	}
	_, _ = s.CreatePost(ctx, types.Post{Title: "t", Content: "c"})
	updated, err := s.UpdatePost(ctx, 1, types.Post{Author: "new author"})
	if err != nil || updated.Author != "new author" {
		t.Fatalf("author not updated")
	}
	updated, err = s.UpdatePost(ctx, 1, types.Post{Content: "new content"})
	if err != nil || updated.Content != "new content" {
		t.Fatalf("content not updated")
	}
	res, err := s.ListPostsByTag(ctx, "nomatch")
	if err != nil || len(res) != 0 {
		t.Fatalf("expected empty for nomatch")
	}
}
