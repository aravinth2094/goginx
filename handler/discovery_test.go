package handler

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func newDiscoveryRouter(t *testing.T) (*gin.Engine, *DiscoveryService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	conf := Configuration{Discovery: true}
	h, service := conf.GetDiscoveryHandler()
	r := gin.New()
	r.POST("/discovery", h)
	return r, service
}

func register(r *gin.Engine, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/discovery", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestDiscoveryRegister(t *testing.T) {
	r, service := newDiscoveryRouter(t)
	if w := register(r, `{"service":"api","host":"127.0.0.1","port":8080}`); w.Code != http.StatusOK {
		t.Fatalf("register: got %d %s", w.Code, w.Body.String())
	}
	client, err := service.GetService("api")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}
	if client.Host != "127.0.0.1" || client.Port != 8080 || !client.Active {
		t.Errorf("unexpected client %+v", client)
	}
}

func TestDiscoveryRegisterValidation(t *testing.T) {
	r, _ := newDiscoveryRouter(t)
	for _, body := range []string{
		`{"host":"127.0.0.1","port":8080}`,
		`{"service":"api","port":8080}`,
		`{"service":"api","host":"127.0.0.1","port":0}`,
		`{"service":"api","host":"127.0.0.1","port":70000}`,
		`not json`,
	} {
		if w := register(r, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", body, w.Code)
		}
	}
}

func TestDiscoveryReRegisterReactivates(t *testing.T) {
	r, service := newDiscoveryRouter(t)
	body := `{"service":"api","host":"127.0.0.1","port":8080}`
	register(r, body)
	client, _ := service.GetService("api")
	service.MarkInactive(client)
	if _, err := service.GetService("api"); err == nil {
		t.Fatal("expected no active service after MarkInactive")
	}
	register(r, body)
	if n := len(service.services["api"]); n != 1 {
		t.Errorf("re-register duplicated the client: %d entries", n)
	}
	if _, err := service.GetService("api"); err != nil {
		t.Errorf("re-register did not reactivate: %v", err)
	}
}

func TestDiscoveryGetServiceSkipsInactive(t *testing.T) {
	service := NewDiscoveryService()
	if _, err := service.GetService("missing"); err == nil {
		t.Error("expected error for unknown service")
	}
	service.AppendService(&DiscoveryClient{Service: "api", Host: "a", Port: 1, Active: true})
	service.AppendService(&DiscoveryClient{Service: "api", Host: "b", Port: 1, Active: true})
	service.MarkInactive(&DiscoveryClient{Service: "api", Host: "a", Port: 1})
	for i := 0; i < 4; i++ {
		client, err := service.GetService("api")
		if err != nil || client.Host != "b" {
			t.Fatalf("round %d: got %+v, %v", i, client, err)
		}
	}
}

func TestDiscoveryHeartBeat(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	up := ln.Addr().(*net.TCPAddr).Port
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	down := closed.Addr().(*net.TCPAddr).Port
	closed.Close()

	service := NewDiscoveryService()
	service.AppendService(&DiscoveryClient{Service: "api", Host: "127.0.0.1", Port: up, Active: false})
	service.AppendService(&DiscoveryClient{Service: "api", Host: "127.0.0.1", Port: down, Active: true})
	service.checkServices()
	for _, c := range service.services["api"] {
		if want := c.Port == up; c.Active != want {
			t.Errorf("port %d: active=%v, want %v", c.Port, c.Active, want)
		}
	}
}

func TestDiscoveryConcurrent(t *testing.T) {
	r, service := newDiscoveryRouter(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); register(r, `{"service":"api","host":"127.0.0.1","port":1}`) }()
		go func() { defer wg.Done(); service.GetService("api") }()
		go func() { defer wg.Done(); service.checkServices() }()
	}
	wg.Wait()
}

func TestDiscoveryToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	conf := Configuration{Discovery: true, DiscoveryToken: "s3cret"}
	h, service := conf.GetDiscoveryHandler()
	r := gin.New()
	r.POST("/discovery", h)
	body := `{"service":"api","host":"127.0.0.1","port":8080}`
	for auth, want := range map[string]int{
		"":              http.StatusUnauthorized,
		"Bearer wrong":  http.StatusUnauthorized,
		"s3cret":        http.StatusUnauthorized,
		"Bearer s3cret": http.StatusOK,
	} {
		req := httptest.NewRequest(http.MethodPost, "/discovery", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("Authorization %q: got %d, want %d", auth, w.Code, want)
		}
	}
	if _, err := service.GetService("api"); err != nil {
		t.Errorf("registration with the right token was not stored: %v", err)
	}
}
