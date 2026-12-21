package main

import (
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"

	"github.com/gin-gonic/gin"
)

// newRouter は設定検証とルート・ミドルウェア登録を行いHTTPルーターを構築する。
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

	router.GET("/health", app.getHealth)
	router.GET("/meow", app.sayMeow)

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

// catSound は応答する猫の鳴き声とその言語を保持する。
type catSound struct {
	Language string `json:"language"`
	Message  string `json:"message"`
}

// catSounds は /meow がランダムに選択する多言語の鳴き声一覧を保持する。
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

// sayMeow はランダムに選んだ鳴き声をJSONで返す。
func (app *application) sayMeow(c *gin.Context) {
	selected := catSounds[rand.IntN(len(catSounds))]

	c.JSON(http.StatusOK, gin.H{
		"language": selected.Language,
		"message":  selected.Message,
	})
}

// getHealth はサーバーがリクエストに応答可能か示すヘルス情報を返す。
func (app *application) getHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}
