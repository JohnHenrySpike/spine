package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	apikeyService "github.com/rendau/spine/internal/domain/apikey/service"
	oauthService "github.com/rendau/spine/internal/domain/oauth/service"
)

const rpcPeekMaxBytes = 64 * 1024

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func (h *Handler) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()

		if ip := extractClientIP(r); ip != "" {
			r = r.WithContext(context.WithValue(r.Context(), ctxKeyClientIP, ip))
		}
		rpcMethod := peekRPCMethod(r)
		rec := &statusRecorder{ResponseWriter: w}

		next.ServeHTTP(rec, r)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		slog.Info("mcp: request",
			"method", r.Method,
			"path", r.URL.Path,
			"rpc_method", rpcMethod,
			"status", status,
			"duration_ms", time.Since(started).Milliseconds(),
			"credential", credentialKind(r),
			"mcp_session", r.Header.Get("Mcp-Session-Id") != "",
			"client_ip", clientIP(r),
			"cf_ray", r.Header.Get("Cf-Ray"),
			"user_agent", r.UserAgent(),
		)
	})
}

func peekRPCMethod(r *http.Request) string {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return ""
	}

	head, err := io.ReadAll(io.LimitReader(r.Body, rpcPeekMaxBytes+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
	if err != nil || len(head) > rpcPeekMaxBytes {
		return ""
	}

	type rpcMessage struct {
		Method string `json:"method"`
	}

	head = bytes.TrimSpace(head)
	if bytes.HasPrefix(head, []byte("[")) {
		var batch []rpcMessage
		if json.Unmarshal(head, &batch) != nil {
			return ""
		}
		methods := make([]string, 0, len(batch))
		for _, m := range batch {
			methods = append(methods, m.Method)
		}
		return strings.Join(methods, ",")
	}

	var msg rpcMessage
	if json.Unmarshal(head, &msg) != nil {
		return ""
	}
	return msg.Method
}

func credentialKind(r *http.Request) string {
	credential := bearerToken(r.Header.Get("Authorization"))
	switch {
	case credential == "":
		return "none"
	case strings.HasPrefix(credential, oauthService.AccessTokenPrefix):
		return "oauth"
	case strings.HasPrefix(credential, apikeyService.KeyPrefix):
		return "api_key"
	}
	return "unknown"
}

func extractClientIP(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip")); v != "" {
		return v
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if first = strings.TrimSpace(first); first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-Ip")); xri != "" {
		return xri
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func clientIP(r *http.Request) string {
	v, _ := r.Context().Value(ctxKeyClientIP).(string)
	return v
}
