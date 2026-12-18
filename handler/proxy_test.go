package handler

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type seenRequest struct {
	path, query, rawURI string
	header              http.Header
}

// newBackend records the last request and answers with name in the body.
func newBackend(t *testing.T, name string, seen *seenRequest) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = seenRequest{r.URL.Path, r.URL.RawQuery, r.RequestURI, r.Header.Clone()}
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		w.Header().Add("Set-Cookie", "a=1")
		w.Header().Add("Set-Cookie", "b=2")
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte(name))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func hostPort(t *testing.T, srv *httptest.Server) (string, int) {
	t.Helper()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	return host, p
}

func serve(r *gin.Engine, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func proxyRouter(conf *Configuration, route Route, ds *DiscoveryService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET(route.Path, route.GetCoreHandler(conf, http.MethodGet, ds))
	return r
}

func TestProxyToDiscoveredService(t *testing.T) {
	var seen seenRequest
	static := newBackend(t, "static", nil)
	discovered := newBackend(t, "discovered", &seen)
	conf := &Configuration{Discovery: true, Upstreams: map[string][]string{"api": {static.URL}}}
	route := Route{Path: "/search", ForwardUrl: "api:/anything"}
	ds := NewDiscoveryService()
	r := proxyRouter(conf, route, ds)

	// Nothing registered yet: the configured upstream answers.
	if w := serve(r, httptest.NewRequest(http.MethodGet, "/search", nil)); w.Code != http.StatusOK || w.Body.String() != "static" {
		t.Fatalf("before registration: got %d %q", w.Code, w.Body.String())
	}

	host, port := hostPort(t, discovered)
	ds.AppendService(&DiscoveryClient{Service: "api", Host: host, Port: port, Active: true})
	w := serve(r, httptest.NewRequest(http.MethodGet, "/search?q=1", nil))
	if w.Code != http.StatusOK || w.Body.String() != "discovered" {
		t.Fatalf("after registration: got %d %q", w.Code, w.Body.String())
	}
	if seen.path != "/anything" || seen.query != "q=1" {
		t.Errorf("backend saw path %q query %q", seen.path, seen.query)
	}
}

func TestProxyDiscoveredServiceDown(t *testing.T) {
	static := newBackend(t, "static", nil)
	conf := &Configuration{Discovery: true, Upstreams: map[string][]string{"api": {static.URL}}}
	route := Route{Path: "/x", ForwardUrl: "api:/"}
	ds := NewDiscoveryService()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	ds.AppendService(&DiscoveryClient{Service: "api", Host: "127.0.0.1", Port: port, Active: true})
	r := proxyRouter(conf, route, ds)

	if w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil)); w.Code != http.StatusBadGateway {
		t.Fatalf("dead service: got %d", w.Code)
	}
	if w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil)); w.Body.String() != "static" {
		t.Fatalf("after marking inactive: got %d %q", w.Code, w.Body.String())
	}
}

func TestProxyDiscoveryIgnoresPlainURLs(t *testing.T) {
	backend := newBackend(t, "plain", nil)
	conf := &Configuration{Discovery: true}
	route := Route{Path: "/x", ForwardUrl: backend.URL + "/"}
	r := proxyRouter(conf, route, NewDiscoveryService())
	if w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil)); w.Body.String() != "plain" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}

func TestProxyHeaders(t *testing.T) {
	var seen seenRequest
	backend := newBackend(t, "ok", &seen)
	conf := &Configuration{}
	route := Route{Path: "/x", ForwardUrl: backend.URL + "/x", ForwardIp: true, CustomHeaders: map[string]string{"X-Custom": "c"}}
	r := proxyRouter(conf, route, nil)

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.RemoteAddr = "10.1.2.3:5555"
	req.Header.Add("Accept", "text/plain")
	req.Header.Add("Accept", "text/html")
	req.Header.Set("Connection", "X-Drop")
	req.Header.Set("X-Drop", "1")
	req.Header.Set("Proxy-Authorization", "secret")
	w := serve(r, req)

	if got := seen.header.Values("Accept"); len(got) != 2 {
		t.Errorf("Accept values forwarded: %v", got)
	}
	if got := seen.header.Get("X-Forwarded-For"); got != "10.1.2.3" {
		t.Errorf("X-Forwarded-For = %q", got)
	}
	if seen.header.Get("X-Custom") != "c" {
		t.Error("custom header missing")
	}
	for _, h := range []string{"X-Drop", "Proxy-Authorization"} {
		if seen.header.Get(h) != "" {
			t.Errorf("%s was forwarded", h)
		}
	}
	if strings.Contains(seen.rawURI, "?") {
		t.Errorf("empty query added a '?': %q", seen.rawURI)
	}
	if got := w.Header().Values("Set-Cookie"); len(got) != 2 {
		t.Errorf("Set-Cookie values returned: %v", got)
	}
}

func TestProxyPassesRedirectsThrough(t *testing.T) {
	backend := newBackend(t, "ok", nil)
	route := Route{Path: "/x", ForwardUrl: backend.URL + "/redirect"}
	r := proxyRouter(&Configuration{}, route, nil)
	w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/elsewhere" {
		t.Fatalf("got %d Location %q", w.Code, w.Header().Get("Location"))
	}
}

func TestProxyRouteHeadersWin(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://upstream.example")
		w.Header().Set("X-Upstream", "1")
	}))
	defer backend.Close()
	route := Route{Path: "/x", ForwardUrl: backend.URL + "/", Cors: CorsConfig{Origin: "*"}}
	r := proxyRouter(&Configuration{}, route, nil)
	w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil))
	if got := w.Header().Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "*" {
		t.Errorf("Access-Control-Allow-Origin = %v", got)
	}
	if w.Header().Get("X-Upstream") != "1" {
		t.Error("upstream header missing")
	}
}

func TestProxyDiscoveryOnlyRoute(t *testing.T) {
	conf := &Configuration{Listen: ":80", Log: "log", Discovery: true,
		Routes: []Route{{Path: "/x", ForwardUrl: "orders:/v1", AllowedMethods: []string{"GET"}}}}
	if err := conf.Validate(); err != nil {
		t.Fatalf("discovery-only route rejected: %v", err)
	}
	ds := NewDiscoveryService()
	r := proxyRouter(conf, conf.Routes[0], ds)
	if w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil)); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nothing registered: got %d %s", w.Code, w.Body.String())
	}
	var seen seenRequest
	backend := newBackend(t, "orders", &seen)
	host, port := hostPort(t, backend)
	ds.AppendService(&DiscoveryClient{Service: "orders", Host: host, Port: port, Active: true})
	if w := serve(r, httptest.NewRequest(http.MethodGet, "/x", nil)); w.Body.String() != "orders" || seen.path != "/v1" {
		t.Fatalf("registered: got %d %q, path %q", w.Code, w.Body.String(), seen.path)
	}

	conf.Discovery = false
	if err := conf.Validate(); err == nil {
		t.Error("route to an unknown upstream accepted without discovery")
	}
}

func TestProxyStreamsBody(t *testing.T) {
	var got string
	var length int64
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, length = string(b), r.ContentLength
	}))
	defer backend.Close()
	route := Route{Path: "/x", ForwardUrl: backend.URL + "/"}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/x", route.GetCoreHandler(&Configuration{}, http.MethodPost, nil))
	serve(r, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("hello")))
	if got != "hello" || length != 5 {
		t.Errorf("backend got %q (length %d)", got, length)
	}
	serve(r, httptest.NewRequest(http.MethodPost, "/x", nil))
	if got != "" || length != 0 {
		t.Errorf("empty body: backend got %q (length %d)", got, length)
	}
}
