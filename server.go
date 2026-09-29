package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func newRouter(app *application) (*gin.Engine, error) {
	router := gin.Default()
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, err
	}

	router.GET("/hello", app.sayHello)

	ytdlpGroup := router.Group("/ytdlp")
	ytdlpGroup.Use(corsMiddleware(app.config.CORSAllowedOrigin))
	ytdlpGroup.OPTIONS("/*path", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	ytdlpGroup.POST("/request", app.downloadFromURL)
	ytdlpGroup.GET("/tasks/:id", app.getTaskStatus)
	return router, nil
}

func corsMiddleware(allowedOrigin string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			c.Writer.Header().Add("Vary", "Origin")
		}
		if c.Request.Method == http.MethodOptions {
			if origin != "" && (allowedOrigin == "" || origin != allowedOrigin) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			if origin == "" {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}

			c.Header("Access-Control-Allow-Origin", allowedOrigin)
			c.Writer.Header().Add("Vary", "Access-Control-Request-Method")
			c.Writer.Header().Add("Vary", "Access-Control-Request-Headers")
			c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		if allowedOrigin == "" || origin != allowedOrigin {
			c.Next()
			return
		}

		c.Header("Access-Control-Allow-Origin", allowedOrigin)
		c.Next()
	}
}

func (app *application) sayHello(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "hello world",
	})
}
