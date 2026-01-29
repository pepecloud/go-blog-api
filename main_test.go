package main

import (
	"os"
	"syscall"
	"testing"
	"time"
)

func TestRunGracefulShutdown(t *testing.T) {
	stop := make(chan os.Signal, 1)
	go func() {
		time.Sleep(50 * time.Millisecond)
		stop <- syscall.SIGTERM
	}()
	run("127.0.0.1:0", stop)
}

func TestMainFunction(t *testing.T) {
	t.Setenv("ADDR", "127.0.0.1:0")
	done := make(chan struct{})
	go func() {
		main()
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("main did not exit on signal")
	}
}

func TestMainUsesDefaultAddr(t *testing.T) {
	t.Setenv("ADDR", "")
	done := make(chan struct{})
	go func() {
		main()
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("main did not exit on signal with default addr")
	}
}

func TestRunBadAddress(t *testing.T) {
	stop := make(chan os.Signal, 1)
	go func() {
		time.Sleep(20 * time.Millisecond)
		stop <- syscall.SIGTERM
	}()
	run("bad:addr", stop)
}

func TestRunImmediateStop(t *testing.T) {
	stop := make(chan os.Signal)
	close(stop)
	run("127.0.0.1:0", stop)
}

func TestResolveAddr(t *testing.T) {
	t.Setenv("ADDR", "")
	if resolveAddr() != defaultAddr {
		t.Fatalf("expected default addr")
	}
	t.Setenv("ADDR", "1.2.3.4:9999")
	if resolveAddr() != "1.2.3.4:9999" {
		t.Fatalf("expected env addr")
	}
}

func TestCaptureSignals(t *testing.T) {
	ch := captureSignals()
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("did not receive signal")
	}
}
