package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/config"
)

const (
	defaultMaxRequestBodyBytes = 1 << 20
	shutdownTimeout            = 10 * time.Second
)

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// RunStdio 通过标准输入输出或自定义流以 stdio 传输运行 MCP Server。
func RunStdio(ctx context.Context, srv *sdkmcp.Server, in io.Reader, out io.Writer) error {
	if srv == nil {
		return fmt.Errorf("MCP Server 不能为空")
	}
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	var transport sdkmcp.Transport
	if in == os.Stdin && out == os.Stdout {
		transport = &sdkmcp.StdioTransport{}
	} else {
		rc, ok := in.(io.ReadCloser)
		if !ok {
			rc = io.NopCloser(in)
		}
		wc, ok := out.(io.WriteCloser)
		if !ok {
			wc = nopWriteCloser{Writer: out}
		}
		transport = &sdkmcp.IOTransport{Reader: rc, Writer: wc}
	}
	err := srv.Run(ctx, transport)
	// 收到上层信号取消（如 SIGINT/SIGTERM）时按正常优雅停机退出。
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return err
}

// NewHTTPHandler 构建包含健康检查、反代 Host/Origin 保护、固定 Bearer 鉴权和无状态 Streamable HTTP 的处理器。
func NewHTTPHandler(srv *sdkmcp.Server, cfg config.MCP, logger *slog.Logger) (http.Handler, error) {
	if srv == nil {
		return nil, fmt.Errorf("MCP Server 不能为空")
	}
	if err := cfg.ValidateForHTTP(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	var handler http.Handler = sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server {
		return srv
	}, &sdkmcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 false,
		Logger:                       logger,
		DisableLocalhostProtection:   cfg.TrustedProxy,
		MaxRequestBodyBytes:          defaultMaxRequestBodyBytes,
		PropagateRequestCancellation: true,
	})

	token := strings.TrimSpace(cfg.Token)
	if token != "" {
		expected := []byte(token)
		verifier := func(_ context.Context, provided string, _ *http.Request) (*auth.TokenInfo, error) {
			if subtle.ConstantTimeCompare([]byte(provided), expected) != 1 {
				return nil, auth.ErrInvalidToken
			}
			return &auth.TokenInfo{UserID: "owner"}, nil
		}
		handler = auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{
			AllowMissingExpiration: true,
		})(handler)
	} else {
		logger.Warn("MCP HTTP 服务未启用 Bearer Token 鉴权，请确保仅限本机或受信内网访问", "listen", cfg.Listen, "path", cfg.Path)
	}

	// 使用标准库 CrossOriginProtection 拦截未授权的浏览器跨站请求，避免 DNS Rebinding 与 CSRF。
	cop := http.NewCrossOriginProtection()
	for _, origin := range cfg.AllowedOrigins {
		if err := cop.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("配置允许的 Origin %q: %w", origin, err)
		}
	}
	handler = cop.Handler(handler)

	if len(cfg.AllowedOrigins) > 0 {
		handler = corsMiddleware(cfg.AllowedOrigins, handler)
	}
	if cfg.TrustedProxy {
		handler = allowedHostsMiddleware(cfg.AllowedHosts, handler)
	}
	handler = accessLogMiddleware(logger, handler)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.Handle(cfg.Path, handler)
	return mux, nil
}

// ServeHTTP 启动 MCP Streamable HTTP 服务并监听 ctx 取消执行优雅停机。
func ServeHTTP(ctx context.Context, srv *sdkmcp.Server, cfg config.MCP, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	handler, err := NewHTTPHandler(srv, cfg, logger)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", cfg.Listen, err)
	}
	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer cancel()
			if err := httpSrv.Shutdown(shutdownCtx); err != nil {
				logger.Warn("MCP HTTP 服务优雅停机异常", "error", err)
			}
		case <-done:
		}
	}()

	logger.Info("MCP Streamable HTTP 服务已启动",
		"listen", ln.Addr().String(),
		"path", cfg.Path,
		"auth_enabled", strings.TrimSpace(cfg.Token) != "",
		"trusted_proxy", cfg.TrustedProxy,
	)

	err = httpSrv.Serve(ln)
	close(done)
	if errors.Is(err, http.ErrServerClosed) {
		logger.Info("MCP Streamable HTTP 服务已停止")
		return nil
	}
	return fmt.Errorf("运行 MCP HTTP 服务: %w", err)
}

func allowedHostsMiddleware(allowed []string, next http.Handler) http.Handler {
	normalized := make([]string, 0, len(allowed))
	for _, h := range allowed {
		normalized = append(normalized, strings.ToLower(strings.TrimSpace(h)))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !matchAllowedHost(r.Host, normalized) {
			http.Error(w, fmt.Sprintf("Forbidden: invalid Host header %q", r.Host), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func matchAllowedHost(reqHost string, allowed []string) bool {
	raw := strings.ToLower(strings.TrimSpace(reqHost))
	if raw == "" {
		return false
	}
	reqHostname := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		reqHostname = h
	}
	for _, candidate := range allowed {
		if candidate == raw {
			return true
		}
		// 若白名单条目未指定端口，则按主机名匹配任意端口（便于反代转发标准 80/443 或自定义端口）。
		if _, _, err := net.SplitHostPort(candidate); err != nil && candidate == reqHostname {
			return true
		}
	}
	return false
}

func corsMiddleware(allowedOrigins []string, next http.Handler) http.Handler {
	set := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		set[strings.ToLower(strings.TrimSpace(o))] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			if _, ok := set[strings.ToLower(origin)]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, MCP-Protocol-Version, Mcp-Method, Mcp-Name, Mcp-Session-Id")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func accessLogMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Info("MCP HTTP 请求完成",
			"method", r.Method,
			"path", r.URL.Path,
			"mcp_method", r.Header.Get("Mcp-Method"),
			"mcp_name", r.Header.Get("Mcp-Name"),
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote_addr", r.RemoteAddr,
		)
	})
}
