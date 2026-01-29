package handlers

import (
	"context"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type contextKey string

const requestIDKey contextKey = "requestID"

// Metrics хранит счётчики запросов в памяти для мониторинга
type Metrics struct {
	TotalRequests atomic.Int64
	ByPath        sync.Map
}

// Inc увеличивает счётчики метрик
func (m *Metrics) Inc(path string) {
	m.TotalRequests.Add(1)
	if path == "" {
		return
	}
	val, _ := m.ByPath.LoadOrStore(path, new(atomic.Int64))
	if counter, ok := val.(*atomic.Int64); ok {
		counter.Add(1)
	}
}

// LoggingResponseWriter перехватывает статус и размер ответа для логирования
type LoggingResponseWriter struct {
	http.ResponseWriter
	Status int
	Bytes  int
}

func (lrw *LoggingResponseWriter) WriteHeader(statusCode int) {
	lrw.Status = statusCode
	lrw.ResponseWriter.WriteHeader(statusCode)
}

func (lrw *LoggingResponseWriter) Write(b []byte) (int, error) {
	if lrw.Status == 0 {
		lrw.Status = http.StatusOK
	}
	n, err := lrw.ResponseWriter.Write(b)
	lrw.Bytes += n
	return n, err
}

// RequestID присваивает уникальный идентификатор запросу и добавляет его в заголовки ответа
func RequestID(next http.Handler) http.Handler {
	var counter atomic.Uint64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := counter.Add(1)
		reqID := strconv.FormatUint(id, 36)
		ctx := context.WithValue(r.Context(), requestIDKey, reqID)
		w.Header().Set("X-Request-ID", reqID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// WithLogging логирует метаданные запросов и ответов
func WithLogging(logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			lrw := &LoggingResponseWriter{ResponseWriter: w}
			next.ServeHTTP(lrw, r)
			reqID, _ := r.Context().Value(requestIDKey).(string)
			logger.Printf("method=%s path=%s status=%d duration=%s bytes=%d req_id=%s",
				r.Method, r.URL.Path, lrw.Status, time.Since(start), lrw.Bytes, reqID)
		})
	}
}

// WithCORS устанавливает разрешающие CORS заголовки
func WithCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		headers.Set("Access-Control-Allow-Origin", "*")
		headers.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID")
		headers.Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		headers.Set("Access-Control-Expose-Headers", "X-Request-ID")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RateLimiter ограничивает количество запросов с одного IP-адреса
type RateLimiter struct {
	limit   int
	window  time.Duration
	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	count int
	reset time.Time
}

// NewRateLimiter создаёт ограничитель с указанным лимитом и временным окном
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]*bucket),
	}
}

// WithRateLimit применяет ограничение скорости для каждого IP-адреса
func (rl *RateLimiter) WithRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)

		rl.mu.Lock()
		b, ok := rl.buckets[ip]
		now := time.Now()
		if !ok || now.After(b.reset) {
			b = &bucket{count: 0, reset: now.Add(rl.window)}
			rl.buckets[ip] = b
		}

		if b.count >= rl.limit {
			retryAfter := int(time.Until(b.reset).Seconds()) + 1
			rl.mu.Unlock()
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"превышен лимит запросов"}`))
			return
		}

		b.count++
		rl.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

// WithRecovery предотвращает падение сервера при панике
func WithRecovery(logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Printf("Перехвачена паника: %v", rec)
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusInternalServerError)
					w.Write([]byte(`{"error":"внутренняя ошибка сервера"}`))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// WithMetrics увеличивает счётчики метрик для каждого запроса
func WithMetrics(m *Metrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m.Inc(r.URL.Path)
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	if ip := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); ip != "" {
		parts := strings.Split(ip, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// RequestIDFromContext извлекает идентификатор запроса из контекста для логирования и ответов
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	val, _ := ctx.Value(requestIDKey).(string)
	return val
}
