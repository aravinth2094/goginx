package handler

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	roundrobin "github.com/hlts2/round-robin"
)

// checkAndSendBadGateway answers 502 when the upstream could not be reached.
func checkAndSendBadGateway(c *gin.Context, err error) bool {
	if err != nil {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return true
	}
	return false
}

func checkAndSendError(c *gin.Context, err error) bool {
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		c.Abort()
		return true
	}
	return false
}

func (route Route) addSecureHeaders(c *gin.Context) {
	c.Writer.Header().Add("X-Frame-Options", "DENY")
	c.Writer.Header().Add("X-XSS-Protection", "1; mode=block")
	c.Writer.Header().Add("X-Content-Type-Options", "nosniff")
	c.Writer.Header().Add("Content-Security-Policy", "default-src 'self'")
	c.Writer.Header().Add("Strict-Transport-Security", "max-age=31536000; includeSubDomains; preload")
}

func (route Route) addCorsHeaders(c *gin.Context) {
	if route.Cors.Origin != "" {
		c.Writer.Header().Add("Access-Control-Allow-Origin", route.Cors.Origin)
	}
	if route.Cors.Methods != "" {
		c.Writer.Header().Add("Access-Control-Allow-Methods", route.Cors.Methods)
	}
	if route.Cors.Credentials {
		c.Writer.Header().Add("Access-Control-Allow-Credentials", "true")
	}
	if route.Cors.MaxAge != "" {
		c.Writer.Header().Add("Access-Control-Max-Age", route.Cors.MaxAge)
	}
	if route.Cors.AllowedHeaders != "" {
		c.Writer.Header().Add("Access-Control-Allow-Headers", route.Cors.AllowedHeaders)
	}
	if route.Cors.CacheControl != "" {
		c.Writer.Header().Set("Cache-Control", route.Cors.CacheControl)
	}
	if route.Cors.Vary != "" {
		c.Writer.Header().Add("Vary", route.Cors.Vary)
	}
}

// GetPreflightHandler answers a CORS preflight (OPTIONS) request with the
// route's CORS headers and no body.
func (route Route) GetPreflightHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		if route.SecureHeaders {
			route.addSecureHeaders(c)
		}
		route.addCorsHeaders(c)
		c.AbortWithStatus(http.StatusNoContent)
	}
}

func (conf *Configuration) getLoadBalancer(route Route) (roundrobin.RoundRobin, error) {
	urls := make([]*url.URL, 0)
	upstreams := conf.Upstreams[route.ForwardUrl[0:strings.Index(route.ForwardUrl, ":")]]
	if len(upstreams) == 0 {
		urls = append(urls, &url.URL{
			Host: route.ForwardUrl,
		})
	}
	for _, upstream := range upstreams {
		urls = append(urls, &url.URL{
			Host: upstream + route.ForwardUrl[strings.Index(route.ForwardUrl, ":")+1:],
		})
	}
	return roundrobin.New(urls...)
}

func cidrRangeContains(cidrRange string, checkIP string) bool {
	_, network, err := net.ParseCIDR(cidrRange)
	if err != nil {
		return false
	}
	ip := net.ParseIP(checkIP)
	return network.Contains(ip)
}

func (conf *Configuration) Validate() error {
	if conf.Listen == "" {
		return errors.New("listen address is not set")
	}
	host, port, err := net.SplitHostPort(conf.Listen)
	if err != nil {
		return err
	}
	if host != "" && net.ParseIP(host) == nil {
		if _, err := net.LookupHost(host); err != nil {
			return err
		}
	}
	if port == "0" || port == "" {
		return errors.New("port invalid")
	}
	if port == "80" && (conf.Certificate != "" || conf.Key != "") {
		log.Println("WARNING: You are attempting to run HTTPS server on port 80. Port 443 is recommended.")
	}
	if port == "443" && (conf.Certificate == "" || conf.Key == "") {
		log.Println("WARNING: You are attempting to run HTTP server on port 443. Port 80 is recommended.")
	}
	if conf.Log == "" {
		return errors.New("log file is not set")
	}
	if len(conf.Routes) == 0 {
		return errors.New("no routes are set")
	}
	for _, route := range conf.Routes {
		if route.ForwardUrl == "" || !strings.Contains(route.ForwardUrl, ":") {
			return fmt.Errorf("%s invalid forwardUrl", route.Path)
		}
		if len(route.AllowedMethods) == 0 && route.ForwardUrl[0:strings.Index(route.ForwardUrl, ":")] != "file" {
			return fmt.Errorf("%s must contain atleast one allowedMethod", route.Path)
		}
		for _, method := range route.AllowedMethods {
			if !validMethod(method) {
				return fmt.Errorf("%s has an invalid allowedMethod %q", route.Path, method)
			}
		}
		if route.ForwardUrl[0:strings.Index(route.ForwardUrl, ":")] != "http" && route.ForwardUrl[0:strings.Index(route.ForwardUrl, ":")] != "file" && route.ForwardUrl[0:strings.Index(route.ForwardUrl, ":")] != "https" {
			// With discovery on, a route may name a service that only registers itself.
			if _, ok := conf.Upstreams[route.ForwardUrl[0:strings.Index(route.ForwardUrl, ":")]]; !ok && !conf.Discovery {
				return fmt.Errorf("%s forwardUrl not in upstream", route.ForwardUrl)
			}
		}
		if conf.Discovery && route.Path == "/discovery" {
			return fmt.Errorf("%s is a reserved route", route.Path)
		}
	}
	return nil
}

func NewDiscoveryService() *DiscoveryService {
	return &DiscoveryService{
		services:            make(map[string][]DiscoveryClient),
		serviceCurrentIndex: make(map[string]int),
	}
}

// validMethod reports whether method is made of letters only, which is what
// gin accepts once it is upper-cased.
func validMethod(method string) bool {
	method = strings.TrimSpace(method)
	if method == "" {
		return false
	}
	for _, r := range method {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

func (s *DiscoveryService) GetService(serviceName string) (*DiscoveryClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients := s.services[serviceName]
	if len(clients) == 0 {
		return nil, errors.New("service not found")
	}
	for range clients {
		s.serviceCurrentIndex[serviceName] = (s.serviceCurrentIndex[serviceName] + 1) % len(clients)
		if service := clients[s.serviceCurrentIndex[serviceName]]; service.Active {
			return &service, nil
		}
	}
	return nil, errors.New("no active service found")
}

func (s *DiscoveryService) AppendService(service *DiscoveryClient) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients := s.services[service.Service]
	for i := range clients {
		if clients[i].Host == service.Host && clients[i].Port == service.Port {
			clients[i].Active = true
			return
		}
	}
	s.services[service.Service] = append(clients, *service)
}

func (s *DiscoveryService) HeartBeatServices() {
	for {
		s.checkServices()
		<-time.After(time.Second * 60)
	}
}

func (s *DiscoveryService) checkServices() {
	type target struct {
		service string
		host    string
		port    int
	}
	s.mu.Lock()
	targets := make([]target, 0)
	for _, clients := range s.services {
		for _, client := range clients {
			targets = append(targets, target{client.Service, client.Host, client.Port})
		}
	}
	s.mu.Unlock()
	for _, t := range targets {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(t.host, strconv.Itoa(t.port)), time.Second)
		if err == nil {
			conn.Close()
		}
		s.setActive(t.service, t.host, t.port, err == nil)
	}
}

func (s *DiscoveryService) setActive(serviceName, host string, port int, active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients := s.services[serviceName]
	for i := range clients {
		if clients[i].Host == host && clients[i].Port == port {
			clients[i].Active = active
			return
		}
	}
}

func (s *DiscoveryService) MarkInactive(client *DiscoveryClient) {
	s.setActive(client.Service, client.Host, client.Port, false)
}
