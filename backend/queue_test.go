package main

import (
	"testing"
	"time"
)

func TestRetryDelayUsesExponentialBackoff(t *testing.T) {
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second}
	for attempt, expected := range want {
		if got := retryDelay(attempt + 1); got != expected {
			t.Errorf("retryDelay(%d) = %s; want %s", attempt+1, got, expected)
		}
	}
}

func TestRetryDelayHasMinimumAndMaximum(t *testing.T) {
	if got := retryDelay(0); got != 5*time.Second {
		t.Fatalf("retryDelay(0) = %s; want 5s", got)
	}
	if got := retryDelay(100); got != 5*time.Minute {
		t.Fatalf("retryDelay(100) = %s; want 5m", got)
	}
}
