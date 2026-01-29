package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pepecloud/go-blog-api/handlers"
	"github.com/pepecloud/go-blog-api/store"
)

const (
	defaultAddr     = ":8080"
	readTimeout     = 15 * time.Second
	writeTimeout    = 15 * time.Second
	idleTimeout     = 60 * time.Second
	gracefulTimeout = 10 * time.Second
)

func main() {
	run(resolveAddr(), captureSignals())
}

func resolveAddr() string {
	addr := os.Getenv("ADDR")
	if addr == "" {
		return defaultAddr
	}
	return addr
}

func captureSignals() <-chan os.Signal {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	return stop
}

func run(addr string, stop <-chan os.Signal) {
	logger := log.New(os.Stdout, "[go-blog-api] ", log.LstdFlags|log.Lshortfile)
	metrics := &handlers.Metrics{}
	memStore := store.NewMemoryStore()
	postHandler := &handlers.PostHandler{Store: memStore, Logger: logger, Metrics: metrics}

	mux := http.NewServeMux()
	postHandler.Register(mux)

	limiter := handlers.NewRateLimiter(100, time.Minute)

	// Собираем цепочку middleware
	var handler http.Handler = mux
	handler = handlers.WithMetrics(metrics)(handler)
	handler = limiter.WithRateLimit(handler)
	handler = handlers.WithCORS(handler)
	handler = handlers.WithLogging(logger)(handler)
	handler = handlers.RequestID(handler)
	handler = handlers.WithRecovery(logger)(handler)

	server := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  readTimeout,
		WriteTimeout: writeTimeout,
		IdleTimeout:  idleTimeout,
	}

	// Запускаем сервер в фоне
	logger.Printf("Запускаю сервер на %s", addr)
	errCh := make(chan error, 1)
	go func() {
		errCh <- server.ListenAndServe()
	}()

	select {
	case <-stop:
		logger.Println("Получен сигнал остановки, завершаю работу...")
		ctx, cancel := context.WithTimeout(context.Background(), gracefulTimeout)
		defer cancel()
		shutdownErr := server.Shutdown(ctx)
		if shutdownErr != nil {
			logger.Printf("Ошибка при остановке сервера: %v", shutdownErr)
		} else {
			logger.Println("Сервер успешно остановлен")
		}
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			logger.Printf("Ошибка сервера: %v", err)
		}
	}
}
