package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	oauthService "github.com/rendau/spine/internal/domain/oauth/service"
	sessionModel "github.com/rendau/spine/internal/domain/session/model"
	sessionService "github.com/rendau/spine/internal/domain/session/service"
	usecaseApiKey "github.com/rendau/spine/internal/usecase/apikey"
	usecaseK8ssvc "github.com/rendau/spine/internal/usecase/k8ssvc"
	usecaseMonitoring "github.com/rendau/spine/internal/usecase/monitoring"
	usecaseOAuth "github.com/rendau/spine/internal/usecase/oauth"
	usecaseRouter "github.com/rendau/spine/internal/usecase/router"
	usecaseSnapshot "github.com/rendau/spine/internal/usecase/snapshot"
	usecaseSvc "github.com/rendau/spine/internal/usecase/svc"
)

const (
	serverVersion = "1.0.0"

	sessionIdleTimeout = time.Hour

	serverInstructions = `spine is an internal east-west ESB / service router for Kubernetes.
Data-plane pods (spine-router) route HTTP/1.1 (:80) and gRPC / h2c (:5050) traffic by Host / :authority (<alias>.<spine_domain>, e.g. notifire.spine.internal), automatically identifying caller pods by source Pod IP and load-balancing round-robin across ready target Pod IPs via EndpointSlices.

Usage guidelines:
1. Discovery & inspection:
   - list_k8s_svcs lists live Kubernetes Services in the cluster with detected HTTP/gRPC ports, suggested aliases, and whether each service is already registered in spine.
   - list_svcs / get_svc inspect registered routes in spine (lookup by numeric id or alias) and return ready-to-use client addresses (spine_http_url and spine_grpc_addr) for kusec / env configs.
   - get_status shows the active Snapshot version/hash and all connected spine-router pods with their sync status.
   - get_topology and get_traffic_series query Prometheus metrics (caller -> target RPS, error rate, p50/p95/p99 upstream latency, and router proxy overhead).
2. Direct route management:
   - create_svc, create_svc_batch, update_svc, and delete_svc apply immediately and rebuild/push the Snapshot to all spine-router pods.
   - For kind="k8s" (default), if k8s_namespace is omitted it defaults to "default"; if http_port and grpc_port are omitted (0), create_svc / create_svc_batch infer them from the live Kubernetes Service when available.
   - Note: registering a service in spine makes <alias>.<spine_domain> routable immediately, without affecting existing direct traffic until callers switch their env URLs (e.g. in kusec) to spine_http_url / spine_grpc_addr.`
)

type Handler struct {
	sessionSvc *sessionService.Service

	apiKeyUc     *usecaseApiKey.Usecase
	oauthUc      *usecaseOAuth.Usecase
	svcUc        *usecaseSvc.Usecase
	k8sSvcUc     *usecaseK8ssvc.Usecase
	snapshotUc   *usecaseSnapshot.Usecase
	routerUc     *usecaseRouter.Usecase
	monitoringUc *usecaseMonitoring.Usecase
}

func New(
	sessionSvc *sessionService.Service,
	apiKeyUc *usecaseApiKey.Usecase,
	oauthUc *usecaseOAuth.Usecase,
	svcUc *usecaseSvc.Usecase,
	k8sSvcUc *usecaseK8ssvc.Usecase,
	snapshotUc *usecaseSnapshot.Usecase,
	routerUc *usecaseRouter.Usecase,
	monitoringUc *usecaseMonitoring.Usecase,
) *Handler {
	return &Handler{
		sessionSvc:   sessionSvc,
		apiKeyUc:     apiKeyUc,
		oauthUc:      oauthUc,
		svcUc:        svcUc,
		k8sSvcUc:     k8sSvcUc,
		snapshotUc:   snapshotUc,
		routerUc:     routerUc,
		monitoringUc: monitoringUc,
	}
}

type ctxKeyT int

const (
	ctxKeyPrincipal ctxKeyT = iota
	ctxKeyClientIP
)

func (h *Handler) HTTPHandler() http.Handler {
	streamable := mcpsdk.NewStreamableHTTPHandler(func(r *http.Request) *mcpsdk.Server {
		principal, _ := r.Context().Value(ctxKeyPrincipal).(string)
		if principal == "" {
			return nil
		}
		return h.newSessionServer(principal)
	}, &mcpsdk.StreamableHTTPOptions{
		SessionTimeout: sessionIdleTimeout,
	})

	var oauth *oauthEndpoints
	if h.oauthUc != nil && h.oauthUc.Config().Enabled {
		oauth = newOAuthEndpoints(h.oauthUc)
	}

	mcpHandler := h.authMiddleware(streamable, oauth)
	if oauth == nil {
		return h.withAccessLog(mcpHandler)
	}

	mux := http.NewServeMux()
	oauth.register(mux)
	mux.Handle("/", mcpHandler)

	return h.withAccessLog(mux)
}

func (h *Handler) authMiddleware(next http.Handler, oauth *oauthEndpoints) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		credential := bearerToken(r.Header.Get("Authorization"))
		if credential == "" {
			unauthorized(w, oauth, "", "spine mcp: an api key or OAuth token is required (Authorization: Bearer ...)")
			return
		}

		session, err := h.authenticate(r.Context(), credential)
		if err != nil {
			slog.Warn("mcp: credential rejected", "credential", credentialKind(r), "client_ip", clientIP(r), "error", err)
			unauthorized(w, oauth, "invalid_token", "spine mcp: invalid api key or token")
			return
		}

		ctx := context.WithValue(r.Context(), ctxKeyPrincipal, session.ApiKeyId)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) authenticate(ctx context.Context, credential string) (*sessionModel.Session, error) {
	if strings.HasPrefix(credential, oauthService.AccessTokenPrefix) && h.oauthUc != nil {
		return h.oauthUc.SessionFromToken(ctx, credential)
	}
	return h.apiKeyUc.Authenticate(ctx, credential)
}

func unauthorized(w http.ResponseWriter, oauth *oauthEndpoints, oauthErr, msg string) {
	if oauth != nil {
		value := fmt.Sprintf(`Bearer resource_metadata=%q, scope=%q`, oauth.resourceMetadataURL(), usecaseOAuth.Scope)
		if oauthErr != "" {
			value += fmt.Sprintf(`, error=%q`, oauthErr)
		}
		w.Header().Set("WWW-Authenticate", value)
	}
	http.Error(w, msg, http.StatusUnauthorized)
}

func bearerToken(headerValue string) string {
	parts := strings.Fields(headerValue)
	switch {
	case len(parts) == 1:
		return parts[0]
	case len(parts) == 2 && strings.EqualFold(parts[0], "bearer"):
		return parts[1]
	}
	return ""
}

type sessionServer struct {
	h         *Handler
	principal string
}

func (h *Handler) newSessionServer(principal string) *mcpsdk.Server {
	s := &sessionServer{h: h, principal: principal}

	srv := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "spine",
		Title:   "Spine Internal Service Router",
		Version: serverVersion,
	}, &mcpsdk.ServerOptions{
		Instructions: serverInstructions,
	})

	s.registerTools(srv)

	return srv
}

func (s *sessionServer) toolCtx(ctx context.Context, req *mcpsdk.CallToolRequest) (context.Context, error) {
	credential := ""
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		credential = bearerToken(req.Extra.Header.Get("Authorization"))
	}
	if credential == "" {
		return nil, errKeyMismatch
	}

	session, err := s.h.authenticate(ctx, credential)
	if err != nil {
		return nil, errKeyInvalid
	}
	if session.ApiKeyId != s.principal {
		return nil, errKeyMismatch
	}

	return s.h.sessionSvc.WithContext(ctx, session), nil
}
