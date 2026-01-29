package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pepecloud/go-blog-api/store"
	"github.com/pepecloud/go-blog-api/types"
)

const (
	defaultPage  = 1
	defaultLimit = 10
	maxBodySize  = 1 << 20 // 1MB
)

// PostHandler содержит зависимости для работы с постами
type PostHandler struct {
	Store   store.Store
	Logger  *log.Logger
	Metrics *Metrics
}

// Register регистрирует HTTP-маршруты для операций с постами
func (h *PostHandler) Register(mux *http.ServeMux) {
	mux.Handle("/health", h.timeout(http.HandlerFunc(h.handleHealth)))
	mux.Handle("/api/posts", h.timeout(http.HandlerFunc(h.handlePosts)))
	mux.Handle("/api/posts/", h.timeout(http.HandlerFunc(h.handlePostByID)))
	mux.Handle("/api/posts/tag/", h.timeout(http.HandlerFunc(h.handlePostsByTag)))
}

func (h *PostHandler) timeout(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *PostHandler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, types.Envelope{Data: map[string]string{"status": "ok"}})
}

func (h *PostHandler) handlePosts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listPosts(w, r)
	case http.MethodPost:
		h.createPost(w, r)
	default:
		http.Error(w, "метод не разрешён", http.StatusMethodNotAllowed)
	}
}

func (h *PostHandler) handlePostByID(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/posts/")
	if idStr == "" {
		http.NotFound(w, r)
		return
	}

	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		id, err = h.Store.FindIDByUUID(r.Context(), idStr)
		if err != nil {
			writeError(w, r.Context(), http.StatusBadRequest, "неверный идентификатор поста")
			return
		}
	}

	switch r.Method {
	case http.MethodGet:
		h.getPost(w, r, id)
	case http.MethodPut:
		h.updatePost(w, r, id)
	case http.MethodDelete:
		h.deletePost(w, r, id)
	default:
		http.Error(w, "метод не разрешён", http.StatusMethodNotAllowed)
	}
}

func (h *PostHandler) handlePostsByTag(w http.ResponseWriter, r *http.Request) {
	tag := strings.TrimPrefix(r.URL.Path, "/api/posts/tag/")
	if tag == "" {
		writeError(w, r.Context(), http.StatusBadRequest, "тег обязателен")
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "метод не разрешён", http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	posts, err := h.Store.ListPostsByTag(ctx, tag)
	if err != nil {
		h.internalError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, types.Envelope{Data: posts})
}

func (h *PostHandler) listPosts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, limit := parsePagination(r)
	allPosts, err := h.Store.ListPosts(ctx)
	if err != nil {
		h.internalError(w, ctx, err)
		return
	}

	total := len(allPosts)
	start := (page - 1) * limit
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	paged := allPosts[start:end]

	meta := &types.Meta{Page: page, Limit: limit, Total: total}
	writeJSON(w, http.StatusOK, types.Envelope{Data: paged, Meta: meta})
}

func (h *PostHandler) createPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var input types.Post
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, ctx, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePost(input); err != nil {
		writeError(w, ctx, http.StatusBadRequest, err.Error())
		return
	}
	post, err := h.Store.CreatePost(ctx, input)
	if err != nil {
		h.internalError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusCreated, types.Envelope{Data: post})
}

func (h *PostHandler) getPost(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	post, err := h.Store.GetPost(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, ctx, http.StatusNotFound, "пост не найден")
			return
		}
		h.internalError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, types.Envelope{Data: post})
}

func (h *PostHandler) updatePost(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	var input types.Post
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, ctx, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePostUpdate(input); err != nil {
		writeError(w, ctx, http.StatusBadRequest, err.Error())
		return
	}
	post, err := h.Store.UpdatePost(ctx, id, input)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, ctx, http.StatusNotFound, "пост не найден")
			return
		}
		h.internalError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, types.Envelope{Data: post})
}

func (h *PostHandler) deletePost(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	err := h.Store.DeletePost(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, ctx, http.StatusNotFound, "пост не найден")
			return
		}
		h.internalError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusNoContent, types.Envelope{})
}

func parsePagination(r *http.Request) (int, int) {
	page := defaultPage
	limit := defaultLimit

	if v := r.URL.Query().Get("page"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			page = p
		}
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if l, err := strconv.Atoi(v); err == nil && l > 0 {
			limit = l
		}
	}
	return page, limit
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()

	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodySize))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("неверный формат JSON: %w", err)
	}
	return nil
}

func validatePost(p types.Post) error {
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("заголовок обязателен")
	}
	if strings.TrimSpace(p.Content) == "" {
		return errors.New("содержимое обязательно")
	}
	if p.Tags == nil {
		p.Tags = []string{}
	}
	return nil
}

func validatePostUpdate(p types.Post) error {
	if strings.TrimSpace(p.Title) == "" && strings.TrimSpace(p.Content) == "" && p.Tags == nil && strings.TrimSpace(p.Author) == "" {
		return errors.New("необходимо указать хотя бы одно поле для обновления")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, envelope types.Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(envelope)
}

func writeError(w http.ResponseWriter, ctx context.Context, status int, message string) {
	reqID := RequestIDFromContext(ctx)
	writeJSON(w, status, types.Envelope{
		Error: message,
		Meta:  &types.Meta{Total: 0},
		Data:  map[string]string{"requestId": reqID},
	})
}

func (h *PostHandler) internalError(w http.ResponseWriter, ctx context.Context, err error) {
	h.Logger.Printf("Внутренняя ошибка: %v", err)
	writeError(w, ctx, http.StatusInternalServerError, "внутренняя ошибка сервера")
}
