package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWhitelist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	conf := Configuration{WhiteList: []string{"10.0.0.0/8", "192.168.1.0/24", "172.16.0.5"}}
	r := gin.New()
	r.Use(conf.GetWhitelistHandler())
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	for ip, want := range map[string]int{
		"10.1.2.3":    http.StatusOK,
		"192.168.1.9": http.StatusOK, // matches the second entry only
		"172.16.0.5":  http.StatusOK,
		"172.16.0.6":  http.StatusForbidden,
		"192.168.2.1": http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = ip + ":1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", ip, w.Code, want)
		}
	}
}
