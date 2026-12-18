package app

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aravinth2094/goginx/config"
	"github.com/aravinth2094/goginx/handler"
	"github.com/gin-contrib/cache"
	"github.com/gin-contrib/cache/persistence"
	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/timeout"
	ginzap "github.com/gin-contrib/zap"
	"github.com/gin-gonic/gin"
	"github.com/penglongli/gin-metrics/ginmetrics"
	"go.uber.org/zap"
)

func initialize() string {
	configFileLocation := flag.String("c", "goginx.json", "Goginx configuration file location")
	validate := flag.Bool("V", false, "Validate configuration file")
	help := flag.Bool("h", false, "Print this help")
	flag.Parse()
	if *help {
		flag.Usage()
		os.Exit(0)
	}
	if *validate {
		conf, err := getConfigurationFromFile(*configFileLocation)
		if err != nil {
			log.Fatalln(err)
		}
		if err := conf.Validate(); err != nil {
			log.Fatalln(err)
		}
		os.Exit(0)
	}
	gin.SetMode(gin.ReleaseMode)
	gin.DisableConsoleColor()
	return *configFileLocation
}

func initLogFile(conf *handler.Configuration) error {
	logfile, err := os.OpenFile(conf.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		return err
	}
	gin.DefaultWriter = io.MultiWriter(logfile)
	return nil
}

func getConfigurationFromFile(configurationFile string) (*handler.Configuration, error) {
	conf, err := config.ParseConfig(configurationFile)
	if err != nil {
		return nil, err
	}
	return conf, nil
}

func StartWithConfig(conf *handler.Configuration) error {
	if err := conf.Validate(); err != nil {
		return err
	}
	err := initLogFile(conf)
	if err != nil {
		return err
	}
	r, err := newRouter(conf)
	if err != nil {
		return err
	}
	if conf.Certificate != "" && conf.Key != "" {
		return r.RunTLS(conf.Listen, conf.Certificate, conf.Key)
	}
	return r.Run(conf.Listen)
}

// newRouter builds the engine for a validated configuration. Route setups
// that gin refuses (for example two routes on the same path and method)
// are returned as errors instead of crashing.
func newRouter(conf *handler.Configuration) (r *gin.Engine, err error) {
	defer func() {
		if p := recover(); p != nil {
			r, err = nil, fmt.Errorf("invalid routes: %v", p)
		}
	}()
	r = gin.New()
	// Only proxies listed in trustedProxies may set the client IP through
	// X-Forwarded-For; by default the connecting address is used.
	if err := r.SetTrustedProxies(conf.TrustedProxies); err != nil {
		return nil, err
	}
	logger, _ := zap.NewProduction()
	r.Use(conf.GetLoggingHandler())
	r.Use(ginzap.Ginzap(logger, time.RFC3339, true))
	r.Use(ginzap.RecoveryWithZap(logger, true))
	// The whitelist goes before the metrics endpoint so /metrics is covered too.
	if len(conf.WhiteList) > 0 {
		r.Use(conf.GetWhitelistHandler())
	}
	m := ginmetrics.GetMonitor()
	m.SetMetricPath("/metrics")
	m.SetSlowTime(10)
	m.SetDuration([]float64{0.1, 0.3, 1.2, 5, 10})
	m.Use(r)
	if conf.Compression {
		r.Use(gzip.Gzip(gzip.DefaultCompression))
	}
	var discoveryHandler gin.HandlerFunc
	var discoveryService *handler.DiscoveryService
	if conf.Discovery {
		discoveryHandler, discoveryService = conf.GetDiscoveryHandler()
		r.POST("/discovery", discoveryHandler)
	}
	r.HandleMethodNotAllowed = true
	var store *persistence.InMemoryStore

	for _, route := range conf.Routes {
		if strings.HasPrefix(route.ForwardUrl, "file://") {
			r.StaticFS(route.Path, http.Dir(route.ForwardUrl[7:]))
			continue
		}
		hasOptions := false
		for _, method := range route.AllowedMethods {
			method = strings.ToUpper(strings.TrimSpace(method))
			hasOptions = hasOptions || method == http.MethodOptions
			handlerFunction := route.GetCoreHandler(conf, method, discoveryService)
			// Only GET responses are cached: the cache key is the URL alone,
			// so other methods would share or replay each other's responses.
			if route.Cache > 0 && method == http.MethodGet {
				if store == nil {
					store = persistence.NewInMemoryStore(time.Minute)
				}
				handlerFunction = cache.CachePage(store, time.Duration(route.Cache)*time.Second, handlerFunction)
			}
			handlers := []gin.HandlerFunc{handlerFunction}
			if route.Timeout > 0 {
				handlers = append([]gin.HandlerFunc{
					timeout.New(timeout.WithTimeout(time.Duration(route.Timeout) * time.Millisecond)),
				}, handlers...)
			}
			r.Handle(method, route.Path, handlers...)
		}
		// Answer CORS preflight requests unless the route forwards OPTIONS itself.
		if route.Cors.Origin != "" && !hasOptions {
			r.OPTIONS(route.Path, route.GetPreflightHandler())
		}
	}
	return r, nil
}

func Start() error {
	conf, err := getConfigurationFromFile(initialize())
	if err != nil {
		return err
	}
	return StartWithConfig(conf)
}
