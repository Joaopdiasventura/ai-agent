package api

import (
	"ai-agent/server"
	"net/http"
	"sync"
)

var handlerOnce sync.Once
var sharedHandler http.Handler
var handlerErr error

func Handler(w http.ResponseWriter, r *http.Request) {
	handlerOnce.Do(func() {
		sharedHandler, handlerErr = server.Handler()
	})
	if handlerErr != nil {
		server.WriteServiceUnavailable(w)
		return
	}

	sharedHandler.ServeHTTP(w, r)
}
