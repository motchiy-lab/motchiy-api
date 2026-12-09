package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

func newRouter(app *application) (*gin.Engine, error) {
	if err := app.config.validate(); err != nil {
		return nil, err
	}

	router := gin.Default()
	if err := router.SetTrustedProxies(app.config.TrustedProxyCIDRs); err != nil {
		return nil, err
	}

	proxyNetworks := make([]*net.IPNet, 0, len(app.config.TrustedProxyCIDRs))
	for _, cidr := range app.config.TrustedProxyCIDRs {
		_, network, _ := net.ParseCIDR(cidr)
		proxyNetworks = append(proxyNetworks, network)
	}
	app.trustedProxyNetworks = proxyNetworks
	limiter := newPathRateLimiter()
	router.Use(rateLimitMiddleware(app.config.RateLimits, proxyNetworks, limiter))

	router.GET("/hello", app.sayHello)
	router.GET("/health", app.health)
	router.GET("/meow", app.sayMeow)

	ytdlpGroup := router.Group("/ytdlp")
	ytdlpGroup.Use(corsMiddleware(app.config.CORSAllowedOrigin))
	ytdlpGroup.OPTIONS("/*path", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	ytdlpGroup.POST("/request", app.downloadFromURL)
	ytdlpGroup.GET("/tasks/:id", app.getTaskStatus)

	registeredPaths := make(map[string]struct{})
	for _, route := range router.Routes() {
		registeredPaths[route.Path] = struct{}{}
	}
	for path := range app.config.RateLimits {
		if _, exists := registeredPaths[path]; !exists {
			return nil, fmt.Errorf("rate_limits path %q does not match a registered route", path)
		}
	}

	return router, nil
}

type rateLimitWindow struct {
	start     time.Time
	expiresAt time.Time
	count     int
}

type pathRateLimiter struct {
	mu      sync.Mutex
	windows map[string]rateLimitWindow
	cleanAt time.Time
}

func newPathRateLimiter() *pathRateLimiter {
	return &pathRateLimiter{windows: make(map[string]rateLimitWindow)}
}

func (limiter *pathRateLimiter) allow(path, clientIP string, config RateLimitConfig, now time.Time) (bool, int, int) {
	window := time.Duration(config.WindowSeconds) * time.Second
	windowStart := now.Truncate(window)
	key := path + "\x00" + clientIP

	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	if !now.Before(limiter.cleanAt) {
		for key, entry := range limiter.windows {
			if !now.Before(entry.expiresAt) {
				delete(limiter.windows, key)
			}
		}
		limiter.cleanAt = now.Add(time.Minute)
	}

	entry := limiter.windows[key]
	if !entry.start.Equal(windowStart) {
		entry = rateLimitWindow{start: windowStart, expiresAt: windowStart.Add(window)}
	}
	if entry.count >= config.Requests {
		retryAfter := int(math.Ceil(windowStart.Add(window).Sub(now).Seconds()))
		if retryAfter < 1 {
			retryAfter = 1
		}
		limiter.windows[key] = entry
		return false, 0, retryAfter
	}

	entry.count++
	limiter.windows[key] = entry
	return true, config.Requests - entry.count, 0
}

func rateLimitMiddleware(limits map[string]RateLimitConfig, trustedProxies []*net.IPNet, limiter *pathRateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.FullPath()
		config, limited := limits[path]
		if !limited {
			c.Next()
			return
		}

		clientIP := requestClientIP(c, trustedProxies)
		allowed, remaining, retryAfter := limiter.allow(path, clientIP, config, time.Now())
		c.Header("X-RateLimit-Limit", fmt.Sprint(config.Requests))
		c.Header("X-RateLimit-Remaining", fmt.Sprint(remaining))
		if !allowed {
			c.Header("Retry-After", fmt.Sprint(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded"})
			return
		}

		c.Next()
	}
}

func requestClientIP(c *gin.Context, trustedProxies []*net.IPNet) string {
	remoteAddr := c.Request.RemoteAddr
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		remoteAddr = host
	}
	remoteIP := net.ParseIP(strings.Trim(remoteAddr, "[]"))
	if remoteIP != nil && (remoteIP.IsLoopback() || isTrustedProxy(remoteIP, trustedProxies)) {
		if clientIP := net.ParseIP(strings.TrimSpace(c.GetHeader("CF-Connecting-IP"))); clientIP != nil {
			return clientIP.String()
		}
	}
	return c.ClientIP()
}

func isTrustedProxy(ip net.IP, trustedProxies []*net.IPNet) bool {
	for _, network := range trustedProxies {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func corsMiddleware(allowedOrigins []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		allowedOrigin := containsOrigin(allowedOrigins, origin)
		if origin != "" {
			c.Writer.Header().Add("Vary", "Origin")
		}
		if c.Request.Method == http.MethodOptions {
			if origin != "" && !allowedOrigin {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			if origin == "" {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}

			c.Header("Access-Control-Allow-Origin", origin)
			c.Writer.Header().Add("Vary", "Access-Control-Request-Method")
			c.Writer.Header().Add("Vary", "Access-Control-Request-Headers")
			c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		if !allowedOrigin {
			c.Next()
			return
		}

		c.Header("Access-Control-Allow-Origin", origin)
		c.Next()
	}
}

func containsOrigin(origins []string, origin string) bool {
	if slices.Contains(origins, origin) {
		return true
	}
	return false
}

func (app *application) sayHello(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "hello world",
	})
}

type catSound struct {
	Language string `json:"language"`
	Message  string `json:"message"`
}

var catSounds = []catSound{
	{Language: "ja", Message: "にゃー"},
	{Language: "en", Message: "meow"},
	{Language: "fr", Message: "miaou"},
	{Language: "de", Message: "miau"},
	{Language: "es", Message: "miau"},
	{Language: "it", Message: "miao"},
	{Language: "ko", Message: "야옹"},
	{Language: "zh", Message: "喵"},
	{Language: "ru", Message: "мяу"},
}

func (app *application) sayMeow(c *gin.Context) {
	selected := catSounds[rand.IntN(len(catSounds))]

	c.JSON(http.StatusOK, gin.H{
		"language": selected.Language,
		"message":  selected.Message,
	})
}

func (app *application) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}
