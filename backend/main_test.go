package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFrontendHandlerServesSPAAndAssets(t *testing.T) {
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "index.html"), []byte("<div id=app></div>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "assets", "app.js"), []byte("console.log('app')"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := frontendHandler(directory)

	for _, route := range []string{"/", "/store", "/cart", "/product/last-orbit", "/admin"} {
		t.Run(route, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, route, nil))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `id=app`) {
				t.Fatalf("expected SPA index for %s, got status %d and body %q", route, response.Code, response.Body.String())
			}
		})
	}

	asset := httptest.NewRecorder()
	handler.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if asset.Code != http.StatusOK || !strings.Contains(asset.Body.String(), "console.log") {
		t.Fatalf("expected static asset, got status %d and body %q", asset.Code, asset.Body.String())
	}

	missingAsset := httptest.NewRecorder()
	handler.ServeHTTP(missingAsset, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if missingAsset.Code != http.StatusNotFound {
		t.Fatalf("expected missing asset to return 404, got %d", missingAsset.Code)
	}
}

func TestHTTPServerTimeoutConfiguration(t *testing.T) {
	server := newHTTPServer(":8080", http.NotFoundHandler())
	if server.ReadHeaderTimeout != 5*time.Second || server.ReadTimeout != 30*time.Second ||
		server.WriteTimeout != 30*time.Second || server.IdleTimeout != 60*time.Second {
		t.Fatalf("unexpected HTTP server timeouts: header=%s read=%s write=%s idle=%s",
			server.ReadHeaderTimeout, server.ReadTimeout, server.WriteTimeout, server.IdleTimeout)
	}
}

func TestServeHTTPGracefulShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	requestStarted := make(chan struct{})
	finishRequest := make(chan struct{})
	shutdownStarted := make(chan struct{})
	server := newHTTPServer(listener.Addr().String(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(requestStarted)
		<-finishRequest
		w.WriteHeader(http.StatusOK)
	}))
	server.RegisterOnShutdown(func() { close(shutdownStarted) })
	signals := make(chan os.Signal, 1)
	serveResult := make(chan error, 1)
	go func() { serveResult <- serveHTTP(server, listener, signals) }()
	defer func() { _ = server.Close() }()

	responseResult := make(chan error, 1)
	go func() {
		response, err := http.Get("http://" + listener.Addr().String())
		if err != nil {
			responseResult <- err
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			responseResult <- fmt.Errorf("request returned HTTP %d", response.StatusCode)
			return
		}
		responseResult <- nil
	}()

	select {
	case <-requestStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not start handling the request")
	}
	signals <- os.Interrupt
	select {
	case <-shutdownStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not begin graceful shutdown")
	}
	close(finishRequest)
	select {
	case err := <-responseResult:
		if err != nil {
			t.Fatalf("in-flight request did not complete during shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight request did not finish")
	}
	select {
	case err := <-serveResult:
		if err != nil {
			t.Fatalf("server shutdown returned an error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not exit after graceful shutdown")
	}
}

func TestFrontendBlocksEnvironmentFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".env", ".env.production", "production.env", "prod.env.local", "server.KEY", "db.sql", "app.log", "backup.bak", "cert.pem", ".gitconfig"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		frontendHandler(dir).ServeHTTP(w, httptest.NewRequest("GET", "/"+name, nil))
		if w.Code != http.StatusNotFound {
			t.Fatal("private file served")
		}
	}
}

func TestBrowserOriginProtection(t *testing.T) {
	server := newHTTPServer(":8080", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	for origin, want := range map[string]int{"https://example.com": 204, "https://other.invalid": 403, "": 204} {
		r := httptest.NewRequest("POST", "https://example.com/api/auth/login", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("origin %q got %d want %d", origin, w.Code, want)
		}
	}
}

func TestStrictJSON(t *testing.T) {
	for _, body := range []string{`{"status":"approved"}{}`, `{"status":"ok","unknown":1}`, strings.Repeat(" ", 33) + "{}"} {
		r := httptest.NewRequest("PATCH", "/", strings.NewReader(body))
		var v struct{ Status string }
		if decodeStrictJSON(httptest.NewRecorder(), r, &v, 32) == nil {
			t.Error("accepted invalid update")
		}
	}
}
