package main

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const authRateWindow = time.Minute

type authRateBucket struct {
	started time.Time
	count   int
}

type authRateLimiter struct {
	sync.Mutex
	buckets map[string]authRateBucket
}

var authRates = authRateLimiter{buckets: make(map[string]authRateBucket)}

// Set only on a public Render web service, whose edge overwrites CF-Connecting-IP.
var trustRenderProxy bool

func allowAuthRequest(w http.ResponseWriter, r *http.Request, action string) bool {
	limit := 10
	if action == "register" {
		limit = 5
	}
	if authRates.allow(action, authClientIP(r, trustRenderProxy), time.Now(), limit) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many authentication requests; try again shortly"})
	return false
}

func (l *authRateLimiter) allow(action, clientIP string, now time.Time, limit int) bool {
	// shortcut: buckets are process-local for the single-instance demo; use shared storage before scaling out.
	key := action + ":" + clientIP
	l.Lock()
	defer l.Unlock()
	if l.buckets == nil {
		l.buckets = make(map[string]authRateBucket)
	}
	if len(l.buckets) >= 10000 {
		for key, bucket := range l.buckets {
			if now.Sub(bucket.started) >= authRateWindow {
				delete(l.buckets, key)
			}
		}
		if _, exists := l.buckets[key]; !exists && len(l.buckets) >= 10000 {
			return false
		}
	}
	bucket := l.buckets[key]
	if bucket.started.IsZero() || now.Sub(bucket.started) >= authRateWindow {
		bucket = authRateBucket{started: now}
	}
	if bucket.count >= limit {
		l.buckets[key] = bucket
		return false
	}
	bucket.count++
	l.buckets[key] = bucket
	return true
}

func authClientIP(r *http.Request, trustRender bool) string {
	if trustRender {
		if forwarded := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); forwarded != nil {
			return forwarded.String()
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return ip.String()
		}
		return host
	}
	if ip := net.ParseIP(r.RemoteAddr); ip != nil {
		return ip.String()
	}
	return r.RemoteAddr
}
