package httpx

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/pdxrlj/gt/framework/logx"
)

const (
	defaultAddr              = ":8080"
	defaultReadHeaderTimeout = 10 * time.Second
	defaultShutdownTimeout   = 5 * time.Second
)

// ServerOptions 描述 HTTP 服务的监听与超时配置。未填写的字段使用默认值。
type ServerOptions struct {
	Addr              string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

func (o ServerOptions) withDefaults() ServerOptions {
	if o.Addr == "" {
		o.Addr = defaultAddr
	}
	if o.ReadHeaderTimeout <= 0 {
		o.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	if o.ShutdownTimeout <= 0 {
		o.ShutdownTimeout = defaultShutdownTimeout
	}
	return o
}

// Server 封装启动、优雅关闭与统一的生命周期日志。
// 启动时立即打印一次路由表；若关闭了路由表功能则不打印。
type Server struct {
	base *Base
	opts ServerOptions
}

func NewServer(base *Base, opts ServerOptions) *Server {
	return &Server{base: base, opts: opts.withDefaults()}
}

// Addr 返回实际监听地址。
func (s *Server) Addr() string { return s.opts.Addr }

// Start 阻塞直到服务退出或 ctx 被取消。
func (s *Server) Start(ctx context.Context) error {
	if s.base == nil {
		return errors.New("httpx: base is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	logx.At(ctx, logModule, logx.EventServerStart, "HTTP 服务启动").Str(logx.KeyAddr, s.opts.Addr).Info()
	if s.base.RouteTableEnabled() {
		s.base.PrintRoutesOnce(s.opts.Addr)
	}

	// 直接使用标准库 http.Server，避免 echo 默认无超时导致慢连接长期占用。
	srv := &http.Server{
		Addr:              s.opts.Addr,
		Handler:           s.base.echo,
		ReadHeaderTimeout: s.opts.ReadHeaderTimeout,
		ReadTimeout:       s.opts.ReadTimeout,
		WriteTimeout:      s.opts.WriteTimeout,
		IdleTimeout:       s.opts.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logx.At(ctx, logModule, logx.EventServerStop, "HTTP 服务异常退出").
				Err(err).Str(logx.KeyAddr, s.opts.Addr).Error()
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.opts.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logx.At(ctx, logModule, logx.EventServerStop, "HTTP 服务关闭失败").
				Err(err).Str(logx.KeyAddr, s.opts.Addr).Error()
			return err
		}
		err := <-errCh
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logx.At(ctx, logModule, logx.EventServerStop, "HTTP 服务关闭异常").
				Err(err).Str(logx.KeyAddr, s.opts.Addr).Error()
			return err
		}
		logx.At(ctx, logModule, logx.EventServerStop, "HTTP 服务已停止").
			Str(logx.KeyAddr, s.opts.Addr).Info()
		return nil
	}
}

// Health 是可直接挂到 Raw 上的健康检查处理器。
func Health(c echo.Context) error {
	return c.JSON(http.StatusOK, Response[map[string]string]{
		Code: http.StatusOK,
		Data: map[string]string{"status": "ok"},
	})
}
