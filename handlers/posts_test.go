package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pepecloud/go-blog-api/store"
	"github.com/pepecloud/go-blog-api/types"
)

type failingStore struct{}

func (f failingStore) CreatePost(ctx context.Context, input types.Post) (types.Post, error) {
	return types.Post{}, errors.New("boom")
}
func (f failingStore) GetPost(ctx context.Context, id int64) (types.Post, error) {
	return types.Post{}, errors.New("boom")
}
func (f failingStore) FindIDByUUID(ctx context.Context, uuid string) (int64, error) {
	return 0, errors.New("boom")
}
func (f failingStore) UpdatePost(ctx context.Context, id int64, update types.Post) (types.Post, error) {
	return types.Post{}, errors.New("boom")
}
func (f failingStore) DeletePost(ctx context.Context, id int64) error {
	return errors.New("boom")
}
func (f failingStore) ListPosts(ctx context.Context) ([]types.Post, error) {
	return nil, errors.New("boom")
}
func (f failingStore) ListPostsByTag(ctx context.Context, tag string) ([]types.Post, error) {
	return nil, errors.New("boom")
}

func setupTestServer() (*httptest.Server, *store.MemoryStore) {
	logger := log.New(io.Discard, "", log.LstdFlags)
	mux := http.NewServeMux()
	mem := store.NewMemoryStore()
	handler := &PostHandler{Store: mem, Logger: logger, Metrics: &Metrics{}}
	handler.Register(mux)

	limiter := NewRateLimiter(1000, time.Minute)
	var h http.Handler = mux
	h = limiter.WithRateLimit(h)
	h = WithCORS(h)
	h = RequestID(h)
	h = WithRecovery(logger)(h)

	return httptest.NewServer(h), mem
}

func TestCreateAndGetPost(t *testing.T) {
	ts, _ := setupTestServer()
	defer ts.Close()

	body := `{"title":"Go REST API","content":"Hello","tags":["go","api"],"author":"me"}`
	resp, err := http.Post(ts.URL+"/api/posts", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 got %d", resp.StatusCode)
	}

	var created types.Envelope
	_ = json.NewDecoder(resp.Body).Decode(&created)
	postMap, ok := created.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected data type")
	}
	id := postMap["id"].(string)

	getResp, err := http.Get(ts.URL + "/api/posts/" + id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 got %d", getResp.StatusCode)
	}

	var fetched types.Envelope
	_ = json.NewDecoder(getResp.Body).Decode(&fetched)
	if fetched.Error != "" {
		t.Fatalf("unexpected error: %s", fetched.Error)
	}
}

func TestUpdateDeleteAndList(t *testing.T) {
	ts, mem := setupTestServer()
	defer ts.Close()

	_, _ = mem.CreatePost(context.Background(), types.Post{Title: "first", Content: "body"})

	updateBody := bytes.NewBufferString(`{"title":"updated","tags":["x"]}`)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/posts/1", updateBody)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 got %d", resp.StatusCode)
	}

	listResp, err := http.Get(ts.URL + "/api/posts?page=1&limit=1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	defer listResp.Body.Close()
	var env types.Envelope
	_ = json.NewDecoder(listResp.Body).Decode(&env)
	if env.Meta == nil || env.Meta.Total != 1 {
		t.Fatalf("expected meta total 1")
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/posts/1", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 got %d", delResp.StatusCode)
	}

	if _, err := mem.GetPost(context.Background(), 1); err == nil {
		t.Fatalf("expected not found after delete")
	}
}

func TestValidationAndErrors(t *testing.T) {
	ts, _ := setupTestServer()
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/posts", "application/json", strings.NewReader(`{"content":"no title"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 got %d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/posts/1", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 got %d", resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/api/posts/not-int")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 got %d", resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/api/posts/99")
	if err != nil {
		t.Fatalf("get missing: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 got %d", resp.StatusCode)
	}
}

func TestTagFilter(t *testing.T) {
	ts, mem := setupTestServer()
	defer ts.Close()
	_, _ = mem.CreatePost(context.Background(), types.Post{Title: "go", Content: "c", Tags: []string{"go"}})
	_, _ = mem.CreatePost(context.Background(), types.Post{Title: "rust", Content: "c", Tags: []string{"rust"}})

	resp, err := http.Get(ts.URL + "/api/posts/tag/go")
	if err != nil {
		t.Fatalf("tag: %v", err)
	}
	defer resp.Body.Close()
	var env types.Envelope
	_ = json.NewDecoder(resp.Body).Decode(&env)
	if resp.Header.Get("Access-Control-Allow-Origin") == "" {
		t.Fatalf("cors headers missing")
	}
	if resp.StatusCode != http.StatusOK || env.Data == nil {
		t.Fatalf("unexpected response")
	}

	resp, err = http.Post(ts.URL+"/api/posts/tag/go", "application/json", nil)
	if err != nil {
		t.Fatalf("tag invalid method: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405")
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	logger := log.New(io.Discard, "", log.LstdFlags)
	mux := http.NewServeMux()
	mux.HandleFunc("/limited", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	limiter := NewRateLimiter(1, time.Minute)
	ts := httptest.NewServer(limiter.WithRateLimit(mux))
	defer ts.Close()

	resp, _ := http.Get(ts.URL + "/limited")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected ok")
	}
	resp.Body.Close()
	resp, _ = http.Get(ts.URL + "/limited")
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 got %d", resp.StatusCode)
	}
	resp.Body.Close()
	logger.Print("") // appease coverage for logger usage
}

func TestRecoveryMiddleware(t *testing.T) {
	logger := log.New(io.Discard, "", log.LstdFlags)
	mux := http.NewServeMux()
	mux.HandleFunc("/panic", func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	handler := WithRecovery(logger)(mux)
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500")
	}
}

func TestRequestIDAndMetrics(t *testing.T) {
	logger := log.New(io.Discard, "", log.LstdFlags)
	mux := http.NewServeMux()
	m := &Metrics{}
	mux.HandleFunc("/id", func(w http.ResponseWriter, r *http.Request) {
		id := RequestIDFromContext(r.Context())
		if id == "" {
			t.Fatalf("missing request id")
		}
		w.WriteHeader(http.StatusOK)
	})
	handler := WithMetrics(m)(RequestID(WithLogging(logger)(mux)))
	req := httptest.NewRequest(http.MethodGet, "/id", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected status")
	}
	if m.TotalRequests.Load() != 1 {
		t.Fatalf("metrics not incremented")
	}
}

func TestMetricsIncEmptyPath(t *testing.T) {
	m := &Metrics{}
	m.Inc("")
	if m.TotalRequests.Load() != 1 {
		t.Fatalf("expected total increment")
	}
}

func TestCORSOptionsAndClientIP(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/opts", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	handler := WithCORS(mux)
	req := httptest.NewRequest(http.MethodOptions, "/opts", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for OPTIONS")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/opts", nil)
	req2.RemoteAddr = "bad-addr"
	if ip := clientIP(req2); ip != "bad-addr" {
		t.Fatalf("unexpected ip fallback: %s", ip)
	}
	req2.Header.Set("X-Real-IP", "1.1.1.1")
	if ip := clientIP(req2); ip != "1.1.1.1" {
		t.Fatalf("unexpected ip real: %s", ip)
	}
	req2.Header.Del("X-Real-IP")
	req2.Header.Set("X-Forwarded-For", "2.2.2.2,3.3.3.3")
	if ip := clientIP(req2); ip != "2.2.2.2" {
		t.Fatalf("unexpected ip forwarded: %s", ip)
	}
}

func TestLoggingResponseWriterAndRecovery(t *testing.T) {
	logger := log.New(io.Discard, "", log.LstdFlags)
	mux := http.NewServeMux()
	mux.HandleFunc("/write", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello"))
	})
	handler := WithLogging(logger)(WithRecovery(logger)(mux))
	req := httptest.NewRequest(http.MethodGet, "/write", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200")
	}
}

func TestHealthAndEmptyPagination(t *testing.T) {
	ts, _ := setupTestServer()
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 health")
	}

	resp, err = http.Get(ts.URL + "/api/posts?page=5&limit=2")
	if err != nil {
		t.Fatalf("empty list: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 empty list")
	}
}

func TestInternalErrors(t *testing.T) {
	logger := log.New(io.Discard, "", log.LstdFlags)
	mux := http.NewServeMux()
	handler := &PostHandler{Store: failingStore{}, Logger: logger, Metrics: &Metrics{}}
	handler.Register(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	resp, _ := http.Post(ts.URL+"/api/posts", "application/json", strings.NewReader(`{"title":"x","content":"y"}`))
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 create got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp, _ = http.Get(ts.URL + "/api/posts/1")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 get")
	}
	resp.Body.Close()

	resp, _ = http.Get(ts.URL + "/api/posts/tag/go")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 tag")
	}
	resp.Body.Close()

	resp, _ = http.Get(ts.URL + "/api/posts")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 list")
	}
	resp.Body.Close()

	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/posts/1", strings.NewReader(`{"title":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 update")
	}
	resp.Body.Close()

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/posts/1", nil)
	resp, _ = http.DefaultClient.Do(delReq)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 delete")
	}
	resp.Body.Close()
}

func TestMethodNotAllowedAndBadJSON(t *testing.T) {
	ts, _ := setupTestServer()
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/posts", nil)
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for PATCH")
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/posts/1", nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST on id")
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/posts/tag/", nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty tag")
	}
	resp.Body.Close()

	resp, _ = http.Post(ts.URL+"/api/posts", "application/json", strings.NewReader(`{"title":`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad json")
	}
	resp.Body.Close()
}

func TestRequestIDFromContextNil(t *testing.T) {
	if v := RequestIDFromContext(nil); v != "" {
		t.Fatalf("expected empty request id for nil context")
	}
}

func TestMissingIDAndNotFoundUpdates(t *testing.T) {
	ts, mem := setupTestServer()
	defer ts.Close()
	_, _ = mem.CreatePost(context.Background(), types.Post{Title: "only", Content: "one"})

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/posts/", nil)
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing id path")
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/api/posts/99", strings.NewReader(`{"title":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing post update")
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/posts/99", nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing post delete")
	}
	resp.Body.Close()

	resp, _ = http.Get(ts.URL + "/api/posts?page=10&limit=2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected ok for high page")
	}
	resp.Body.Close()
}

func TestValidatePostHelpers(t *testing.T) {
	if err := validatePost(types.Post{Title: "title", Content: "body"}); err != nil {
		t.Fatalf("expected valid post")
	}
	if err := validatePost(types.Post{Title: "title", Content: ""}); err == nil {
		t.Fatalf("expected content required")
	}
	if err := validatePost(types.Post{Title: " ", Content: "body"}); err == nil {
		t.Fatalf("expected title required")
	}
	if err := validatePostUpdate(types.Post{}); err == nil {
		t.Fatalf("expected update validation error")
	}
}

func TestCreateWithoutTagsAndUpdateBadJSON(t *testing.T) {
	ts, _ := setupTestServer()
	defer ts.Close()

	resp, _ := http.Post(ts.URL+"/api/posts", "application/json", strings.NewReader(`{"title":"no tags","content":"body"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected create without tags")
	}
	resp.Body.Close()

	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/posts/1", strings.NewReader(`{"title":`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad json update")
	}
	resp.Body.Close()

	resp, _ = http.Get(ts.URL + "/api/posts?page=1&limit=5")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected list ok")
	}
	resp.Body.Close()
}
