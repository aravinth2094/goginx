package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/aravinth2094/goginx/handler"
	"github.com/gin-gonic/gin"
)

func do(r *gin.Engine, method, path, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if remote != "" {
		req.RemoteAddr = remote
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// countingBackend answers each request with how many it has seen.
func countingBackend(t *testing.T) *httptest.Server {
	t.Helper()
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strconv.FormatInt(n.Add(1), 10))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMetricsBehindWhitelist(t *testing.T) {
	backend := countingBackend(t)
	conf := &handler.Configuration{
		WhiteList: []string{"10.0.0.1"},
		Routes:    []handler.Route{{Path: "/x", ForwardUrl: backend.URL + "/", AllowedMethods: []string{"GET"}}},
	}
	r, err := newRouter(conf)
	if err != nil {
		t.Fatal(err)
	}
	if w := do(r, http.MethodGet, "/metrics", "203.0.113.7:1"); w.Code != http.StatusForbidden {
		t.Errorf("/metrics from outside the whitelist: got %d", w.Code)
	}
	if w := do(r, http.MethodGet, "/metrics", "10.0.0.1:1"); w.Code != http.StatusOK {
		t.Errorf("/metrics from the whitelist: got %d", w.Code)
	}
}

func TestCacheOnlyGet(t *testing.T) {
	backend := countingBackend(t)
	conf := &handler.Configuration{
		Routes: []handler.Route{{Path: "/x", ForwardUrl: backend.URL + "/", AllowedMethods: []string{"GET", "POST"}, Cache: 60}},
	}
	r, err := newRouter(conf)
	if err != nil {
		t.Fatal(err)
	}
	first := do(r, http.MethodGet, "/x", "").Body.String()
	if again := do(r, http.MethodGet, "/x", "").Body.String(); again != first {
		t.Errorf("GET not cached: %s then %s", first, again)
	}
	p1 := do(r, http.MethodPost, "/x", "").Body.String()
	p2 := do(r, http.MethodPost, "/x", "").Body.String()
	if p1 == first || p1 == p2 {
		t.Errorf("POST was cached: GET %s, POST %s then %s", first, p1, p2)
	}
}

func TestCorsPreflightAndHeaders(t *testing.T) {
	backend := countingBackend(t)
	conf := &handler.Configuration{
		Routes: []handler.Route{{
			Path: "/x", ForwardUrl: backend.URL + "/", AllowedMethods: []string{"get"},
			Cors: handler.CorsConfig{Origin: "*", Methods: "GET", CacheControl: "no-cache", Vary: "Origin"},
		}},
	}
	r, err := newRouter(conf)
	if err != nil {
		t.Fatal(err)
	}
	w := do(r, http.MethodOptions, "/x", "")
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Access-Control-Allow-Methods") != "GET" {
		t.Errorf("preflight: %d %v", w.Code, w.Header())
	}
	if w.Body.Len() != 0 {
		t.Errorf("preflight body %q", w.Body.String())
	}
	w = do(r, http.MethodGet, "/x", "")
	if w.Code != http.StatusOK {
		t.Fatalf("lower-case method route: got %d", w.Code)
	}
	if w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Vary") != "Origin" {
		t.Errorf("cors cache headers: %v", w.Header())
	}
}

func TestConflictingRoutesAreAnError(t *testing.T) {
	backend := countingBackend(t)
	conf := &handler.Configuration{
		Routes: []handler.Route{
			{Path: "/x", ForwardUrl: backend.URL + "/", AllowedMethods: []string{"GET"}},
			{Path: "/x", ForwardUrl: backend.URL + "/", AllowedMethods: []string{"GET"}},
		},
	}
	if _, err := newRouter(conf); err == nil {
		t.Error("expected an error for two GET routes on /x")
	}
}
