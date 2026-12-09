package main

import (
	"fmt"
	"net"
	"net/http"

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
	router.GET("/health", app.getHealth)

	ytdlpGroup := router.Group("/ytdlp")
	ytdlpGroup.Use(corsMiddleware(app.config.CORSAllowedOrigin))
	ytdlpGroup.OPTIONS("/*path", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	ytdlpGroup.POST("/request", app.downloadWithYtdlp)
	ytdlpGroup.GET("/tasks/:id", app.getTaskStatus)

	gallerydlGroup := router.Group("/gallery-dl")
	gallerydlGroup.Use(corsMiddleware(app.config.CORSAllowedOrigin))
	gallerydlGroup.OPTIONS("/*path", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	gallerydlGroup.POST("/request", app.downloadWithGalleryDL)
	gallerydlGroup.GET("/tasks/:id", app.getTaskStatus)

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

func (app *application) sayHello(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "hello world",
	})
}

func (app *application) getHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}
