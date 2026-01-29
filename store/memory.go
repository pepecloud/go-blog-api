package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pepecloud/go-blog-api/types"
)

var (
	// ErrNotFound означает, что пост не найден
	ErrNotFound = errors.New("пост не найден")
)

// Store описывает контракт хранилища, используемый обработчиками
type Store interface {
	CreatePost(ctx context.Context, input types.Post) (types.Post, error)
	GetPost(ctx context.Context, id int64) (types.Post, error)
	FindIDByUUID(ctx context.Context, uuid string) (int64, error)
	UpdatePost(ctx context.Context, id int64, update types.Post) (types.Post, error)
	DeletePost(ctx context.Context, id int64) error
	ListPosts(ctx context.Context) ([]types.Post, error)
	ListPostsByTag(ctx context.Context, tag string) ([]types.Post, error)
}

// MemoryStore — реализация хранилища в памяти
type MemoryStore struct {
	mu      sync.RWMutex
	posts   map[int64]*types.Post
	counter atomic.Int64
}

// NewMemoryStore создаёт новое пустое хранилище в памяти
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		posts: make(map[int64]*types.Post),
	}
}

func (s *MemoryStore) nextID() int64 {
	return s.counter.Add(1)
}

// CreatePost создаёт новый пост и возвращает сохранённую версию
func (s *MemoryStore) CreatePost(ctx context.Context, input types.Post) (types.Post, error) {
	if err := ctx.Err(); err != nil {
		return types.Post{}, err
	}

	id := s.nextID()
	now := time.Now().UTC()
	cloned := input
	cloned.ID = formatUUID(id)
	cloned.CreatedAt = now
	cloned.UpdatedAt = now

	s.mu.Lock()
	s.posts[id] = &cloned
	s.mu.Unlock()
	return cloned, nil
}

// GetPost возвращает один пост по идентификатору
func (s *MemoryStore) GetPost(ctx context.Context, id int64) (types.Post, error) {
	if err := ctx.Err(); err != nil {
		return types.Post{}, err
	}

	s.mu.RLock()
	p, ok := s.posts[id]
	s.mu.RUnlock()
	if !ok {
		return types.Post{}, ErrNotFound
	}
	return *p, nil
}

// FindIDByUUID находит внутренний числовой идентификатор по UUID-строке
func (s *MemoryStore) FindIDByUUID(ctx context.Context, uuid string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for id, p := range s.posts {
		if p.ID == uuid {
			return id, nil
		}
	}
	return 0, ErrNotFound
}

// UpdatePost обновляет существующий пост указанными полями
func (s *MemoryStore) UpdatePost(ctx context.Context, id int64, update types.Post) (types.Post, error) {
	if err := ctx.Err(); err != nil {
		return types.Post{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.posts[id]
	if !ok {
		return types.Post{}, ErrNotFound
	}

	updated := *existing
	if strings.TrimSpace(update.Title) != "" {
		updated.Title = update.Title
	}
	if strings.TrimSpace(update.Content) != "" {
		updated.Content = update.Content
	}
	if update.Tags != nil {
		updated.Tags = update.Tags
	}
	if strings.TrimSpace(update.Author) != "" {
		updated.Author = update.Author
	}
	updated.UpdatedAt = time.Now().UTC()
	s.posts[id] = &updated
	return updated, nil
}

// DeletePost удаляет пост
func (s *MemoryStore) DeletePost(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.posts[id]; !ok {
		return ErrNotFound
	}
	delete(s.posts, id)
	return nil
}

// ListPosts возвращает все посты, отсортированные по дате создания (новые сначала)
func (s *MemoryStore) ListPosts(ctx context.Context) ([]types.Post, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s.mu.RLock()
	posts := make([]types.Post, 0, len(s.posts))
	for _, p := range s.posts {
		posts = append(posts, *p)
	}
	s.mu.RUnlock()

	sort.Slice(posts, func(i, j int) bool {
		return posts[i].CreatedAt.After(posts[j].CreatedAt)
	})
	return posts, nil
}

// ListPostsByTag возвращает посты, содержащие указанный тег
func (s *MemoryStore) ListPostsByTag(ctx context.Context, tag string) ([]types.Post, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tagLower := strings.ToLower(strings.TrimSpace(tag))
	if tagLower == "" {
		return nil, nil
	}

	s.mu.RLock()
	posts := make([]types.Post, 0, len(s.posts))
	for _, p := range s.posts {
		for _, t := range p.Tags {
			if strings.ToLower(t) == tagLower {
				posts = append(posts, *p)
				break
			}
		}
	}
	s.mu.RUnlock()

	sort.Slice(posts, func(i, j int) bool {
		return posts[i].CreatedAt.After(posts[j].CreatedAt)
	})
	return posts, nil
}

func formatUUID(id int64) string {
	now := time.Now().UTC().UnixNano()
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", id, id&0xffff, now&0xffff, (now>>16)&0xffff, now&0xffffffffff)
}
