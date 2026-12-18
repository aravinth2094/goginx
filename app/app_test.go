package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aravinth2094/goginx/handler"
	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) }

func get(r *gin.Engine, remote, xff string) int {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestNewRouterShortForwardUrl(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer backend.Close()
	conf := &handler.Configuration{
		Listen:    ":8080",
		Log:       "log",
		Upstreams: map[string][]string{"a": {backend.URL}},
		Routes:    []handler.Route{{Path: "/x", ForwardUrl: "a:/", AllowedMethods: []string{"GET"}}},
	}
	if err := conf.Validate(); err != nil {
		t.Fatal(err)
	}
	r, err := newRouter(conf)
	if err != nil {
		t.Fatal(err)
	}
	if code := get(r, "127.0.0.1:1", ""); code != http.StatusOK {
		t.Errorf("got %d", code)
	}
}

func TestWhitelistIgnoresSpoofedForwardedFor(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer backend.Close()
	conf := &handler.Configuration{
		WhiteList: []string{"10.0.0.1"},
		Routes:    []handler.Route{{Path: "/x", ForwardUrl: backend.URL + "/", AllowedMethods: []string{"GET"}}},
	}
	r, err := newRouter(conf)
	if err != nil {
		t.Fatal(err)
	}
	if code := get(r, "203.0.113.7:1", "10.0.0.1"); code != http.StatusForbidden {
		t.Errorf("spoofed X-Forwarded-For let the request through: %d", code)
	}

	conf.TrustedProxies = []string{"203.0.113.7"}
	r, err = newRouter(conf)
	if err != nil {
		t.Fatal(err)
	}
	if code := get(r, "203.0.113.7:1", "10.0.0.1"); code != http.StatusOK {
		t.Errorf("trusted proxy's X-Forwarded-For was ignored: %d", code)
	}
}
