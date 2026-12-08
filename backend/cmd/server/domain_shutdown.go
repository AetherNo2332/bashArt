package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

func shutdownHTTPAndWorkers(server *http.Server, workerTimeout time.Duration, serveFailure error, stopWorkers ...func(context.Context) error) error {
	failures := []error{serveFailure}
	httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelHTTP()
	if err := server.Shutdown(httpCtx); err != nil {
		_ = server.Close()
		failures = append(failures, fmt.Errorf("关闭 HTTP 服务：%w", err))
	}
	workerCtx, cancelWorkers := context.WithTimeout(context.Background(), workerTimeout)
	defer cancelWorkers()
	for _, stop := range stopWorkers {
		if err := stop(workerCtx); err != nil {
			failures = append(failures, fmt.Errorf("等待后台任务退出：%w", err))
		}
	}
	return errors.Join(failures...)
}
