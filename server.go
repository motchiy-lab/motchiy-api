package main

import "github.com/gin-gonic/gin"

func newRouter(app *application) (*gin.Engine, error) {
	router := gin.Default()
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, err
	}

	router.GET("/hello", app.sayHello)
	router.POST("/yt-dlp/request/url", app.downloadFromURL)
	router.GET("/ytdlp/tasks/:id", app.getTaskStatus)
	return router, nil
}
