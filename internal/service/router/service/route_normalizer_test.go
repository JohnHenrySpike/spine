package service_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	routerSvc "github.com/rendau/spine/internal/service/router/service"
)

func TestNormalizeHTTPPathAndRouteLabel(t *testing.T) {
	cases := []struct {
		method string
		path   string
		isGRPC bool
		want   string
	}{
		{http.MethodGet, "/", false, "GET /"},
		{http.MethodPost, "/order/948172/confirm", false, "POST /order/:id/confirm"},
		{http.MethodGet, "/api/v1/users/550e8400-e29b-41d4-a716-446655440000/profile", false, "GET /api/v1/users/:uuid/profile"},
		{http.MethodGet, "/api/v2/items/507f1f77bcf86cd799439011", false, "GET /api/v2/items/:id"},
		{http.MethodPost, "/hs/1c_exchange/v2/Document/ORD-2026-99182", false, "POST /hs/1c_exchange/v2/Document/:id"},
		{http.MethodGet, "/oauth2/callback", false, "GET /oauth2/callback"},
		{http.MethodGet, "/a/b/c/d/e/f/g/h", false, "GET /a/b/c/d/e/f/*"},
		{http.MethodPost, "/spine_v1.UsrService/Get", true, "/spine_v1.UsrService/Get"},
		{http.MethodPost, "/invalid-grpc-path", true, "/OTHER"},
	}

	for _, tc := range cases {
		got, _ := routerSvc.NormalizeRouteLabel(tc.method, tc.path, tc.isGRPC)
		assert.Equal(t, tc.want, got, "%s %s (grpc=%v)", tc.method, tc.path, tc.isGRPC)
	}
}
