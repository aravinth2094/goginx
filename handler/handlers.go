package handler

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// proxyClient passes redirects back to the caller instead of following them.
var proxyClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// hopHeaders apply to a single connection and are not forwarded.
var hopHeaders = []string{
	"Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Proxy-Connection",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
}

func removeHopHeaders(header http.Header) {
	for _, h := range header["Connection"] {
		for _, field := range strings.Split(h, ",") {
			if field = strings.TrimSpace(field); field != "" {
				header.Del(field)
			}
		}
	}
	for _, h := range hopHeaders {
		header.Del(h)
	}
}

func (route Route) GetCoreHandler(conf *Configuration, method string, discoveryService *DiscoveryService) gin.HandlerFunc {
	rr, _ := conf.getLoadBalancer(route)
	separator := strings.Index(route.ForwardUrl, ":")
	serviceName, servicePath := route.ForwardUrl[:separator], route.ForwardUrl[separator+1:]
	useDiscovery := conf.Discovery && discoveryService != nil && serviceName != "http" && serviceName != "https"
	// next returns the discovered client, if any, and the URL to forward to.
	// A registered service is preferred; the configured upstreams are the fallback.
	next := func() (*DiscoveryClient, string) {
		if useDiscovery {
			if client, err := discoveryService.GetService(serviceName); err == nil {
				return client, "http://" + net.JoinHostPort(client.Host, strconv.Itoa(client.Port)) + servicePath
			}
		}
		if rr == nil {
			return nil, ""
		}
		return nil, rr.Next().Host
	}
	return func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if checkAndSendError(c, err) {
			return
		}
		ds, host := next()
		if host == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "no active service found"})
			return
		}
		url := strings.TrimRight(host, "/")
		if route.AppendPath {
			url += c.Request.URL.Path
		}
		if c.Request.URL.RawQuery != "" {
			url += "?" + c.Request.URL.RawQuery
		}
		proxyReq, err := http.NewRequestWithContext(c.Request.Context(), method, url, bytes.NewReader(body))
		if checkAndSendError(c, err) {
			return
		}
		proxyReq.Header = c.Request.Header.Clone()
		removeHopHeaders(proxyReq.Header)
		if route.ForwardIp {
			if prior := proxyReq.Header.Get("X-Forwarded-For"); prior != "" {
				proxyReq.Header.Set("X-Forwarded-For", prior+", "+c.ClientIP())
			} else {
				proxyReq.Header.Set("X-Forwarded-For", c.ClientIP())
			}
		}
		if route.SecureHeaders {
			route.addSecureHeaders(c)
		}
		route.addCorsHeaders(c)
		for h, val := range route.CustomHeaders {
			proxyReq.Header.Add(h, val)
		}
		resp, err := proxyClient.Do(proxyReq)
		if checkAndSendError(c, err) {
			if ds != nil {
				discoveryService.MarkInactive(ds)
			}
			return
		}
		defer resp.Body.Close()

		removeHopHeaders(resp.Header)
		for h, vals := range resp.Header {
			// Headers goginx already set (CORS, secure headers) take precedence.
			if _, set := c.Writer.Header()[h]; set {
				continue
			}
			for _, val := range vals {
				c.Writer.Header().Add(h, val)
			}
		}
		c.DataFromReader(resp.StatusCode, resp.ContentLength, resp.Header.Get("Content-Type"), resp.Body, nil)
	}
}

func (conf Configuration) GetWhitelistHandler() gin.HandlerFunc {
	whiteList := make(map[string]bool)
	for _, ip := range conf.WhiteList {
		whiteList[ip] = true
	}
	return func(c *gin.Context) {
		clientIP := c.ClientIP()
		if whiteList[clientIP] {
			return
		}
		for _, ip := range conf.WhiteList {
			if cidrRangeContains(ip, clientIP) {
				return
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": clientIP + " is not allowed"})
	}
}

func (conf Configuration) GetLoggingHandler() gin.HandlerFunc {
	return gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {

		return fmt.Sprintf("%s - [%s] %s %s %s %d %s \"%s\" <%s>\n",
			param.ClientIP,
			param.TimeStamp.Format(time.RFC1123),
			param.Method,
			param.Path,
			param.Request.Proto,
			param.StatusCode,
			param.Latency,
			param.Request.UserAgent(),
			param.ErrorMessage,
		)
	})
}

func (conf Configuration) GetDiscoveryHandler() (gin.HandlerFunc, *DiscoveryService) {
	service := NewDiscoveryService()
	go service.HeartBeatServices()
	return func(c *gin.Context) {
		client := &DiscoveryClient{}
		if err := c.Bind(&client); err != nil {
			c.AbortWithError(http.StatusBadRequest, err)
			return
		}
		if client.Service == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "service name is required"})
			return
		}
		if client.Host == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "service host is required"})
			return
		}
		if client.Port < 1 || client.Port > 65535 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "service port is invalid"})
			return
		}
		client.Active = true
		service.AppendService(client)
	}, service
}
