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
	ytdlpGroup.POST("/request", app.downloadFromURL)
	ytdlpGroup.GET("/tasks/:id", app.getTaskStatus)
	return router, nil
}

func (app *application) sayHello(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "hello world",
	})
}
