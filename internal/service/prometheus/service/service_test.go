package service_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	promModel "github.com/rendau/spine/internal/service/prometheus/model"
	promSvc "github.com/rendau/spine/internal/service/prometheus/service"
)

func TestGetMethodsAndSeriesFilter(t *testing.T) {
	var seenQueries []string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		seenQueries = append(seenQueries, q)
		w.Header().Set("Content-Type", "application/json")

		if strings.HasPrefix(r.URL.Path, "/api/v1/query_range") {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[
				{"metric":{},"values":[[1700000000,"2.5"],[1700000060,"3.1"]]}
			]}}`))
			return
		}

		switch {
		case strings.Contains(q, "spine_request_total"):
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[
				{"metric":{"caller":"order","target":"billing","protocol":"grpc","method":"/billing_v1.BillingService/HoldFunds","status":"ok","code":"OK"},"value":[1700000000,"10.0"]},
				{"metric":{"caller":"order","target":"billing","protocol":"grpc","method":"/billing_v1.BillingService/HoldFunds","status":"error","code":"DEADLINE_EXCEEDED"},"value":[1700000000,"2.0"]},
				{"metric":{"caller":"checkout","target":"order","protocol":"http","method":"POST /order/:id","status":"ok","code":"200"},"value":[1700000000,"25.0"]}
			]}}`))
		case strings.Contains(q, "histogram_quantile(0.95"):
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[
				{"metric":{"caller":"order","target":"billing","protocol":"grpc","method":"/billing_v1.BillingService/HoldFunds"},"value":[1700000000,"0.420"]},
				{"metric":{"caller":"checkout","target":"order","protocol":"http","method":"POST /order/:id"},"value":[1700000000,"0.055"]}
			]}}`))
		default:
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
		}
	}))
	defer mock.Close()

	svc := promSvc.New(mock.URL)

	res, err := svc.GetMethods(context.Background(), promModel.MethodsFilter{Window: "15m"})
	require.NoError(t, err)
	require.True(t, res.Available)
	require.Len(t, res.Methods, 2)

	// TopRPS: checkout -> order (25 rps) первым
	require.Len(t, res.TopRPS, 2)
	assert.Equal(t, "POST /order/:id", res.TopRPS[0].Method)
	assert.Equal(t, 25.0, res.TopRPS[0].RPS)

	// TopSlow: HoldFunds (420 ms) первым
	require.Len(t, res.TopSlow, 2)
	assert.Equal(t, "/billing_v1.BillingService/HoldFunds", res.TopSlow[0].Method)
	assert.Equal(t, 420.0, res.TopSlow[0].P95UpstreamMs)

	// TopErrors: только HoldFunds (error_rps = 2.0, error_rate = 2/12 = 0.1667)
	require.Len(t, res.TopErrors, 1)
	assert.Equal(t, "/billing_v1.BillingService/HoldFunds", res.TopErrors[0].Method)
	assert.Equal(t, 2.0, res.TopErrors[0].ErrorRPS)
	assert.InDelta(t, 0.1667, res.TopErrors[0].ErrorRate, 0.0001)
	require.Len(t, res.TopErrors[0].Codes, 2)
	assert.Equal(t, "OK", res.TopErrors[0].Codes[0].Code)
	assert.Equal(t, "DEADLINE_EXCEEDED", res.TopErrors[0].Codes[1].Code)

	// Проверка фильтрации GetSeries по методу со слэшами и двоеточием
	seenQueries = nil
	ser, err := svc.GetSeries(context.Background(), promModel.SeriesFilter{
		Window:   "15m",
		Caller:   "checkout",
		Target:   "order",
		Protocol: "http",
		Method:   "POST /order/:id",
	})
	require.NoError(t, err)
	require.True(t, ser.Available)
	assert.NotEmpty(t, ser.RPSPoints)
	assert.True(t, strings.Contains(strings.Join(seenQueries, "\n"), `method="POST /order/:id"`))
}
