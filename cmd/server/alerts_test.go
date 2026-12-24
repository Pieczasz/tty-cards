package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

//nolint:paralleltest // swaps the process-wide meter provider
func TestDatabaseUnreachableAlert_CountsAProbeThatGaveUpWaiting(t *testing.T) {
	rules, err := os.ReadFile("../../internal/config/prometheus/alerts.yml")
	require.NoError(t, err)
	require.Contains(t, string(rules),
		`http_server_request_duration_seconds_count{http_route="/healthz",http_response_status_code="503"}`)

	reader := sdkmetric.NewManualReader()
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(previous) })

	port, err := strconv.Atoi(testutil.FreePort(t))
	require.NoError(t, err)
	proberGone := make(chan struct{})
	hungDatabase := func(context.Context) error {
		<-proberGone
		return errors.New("ping timed out")
	}
	cfg := &config.Config{ServerHost: "127.0.0.1", APIPort: port, APIRequestsPerMinute: 1}
	stop, _, err := startStatsAPI(t.Context(), cfg, onlineCount(0), lobbyCounts{}, emptyUsers{}, hungDatabase)
	require.NoError(t, err)
	t.Cleanup(stop)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/healthz", port), nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, context.DeadlineExceeded)
	close(proberGone)

	assert.Eventually(t, func() bool { return failedProbes(t, reader) == 1 }, 5*time.Second, 20*time.Millisecond)
}

func failedProbes(t *testing.T, reader *sdkmetric.ManualReader) uint64 {
	t.Helper()
	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &collected))
	var count uint64
	for _, scope := range collected.ScopeMetrics {
		for _, m := range scope.Metrics {
			histogram, ok := m.Data.(metricdata.Histogram[float64])
			if m.Name != "http.server.request.duration" || !ok {
				continue
			}
			for _, point := range histogram.DataPoints {
				route, _ := point.Attributes.Value("http.route")
				status, _ := point.Attributes.Value("http.response.status_code")
				if route.AsString() == "/healthz" && status.AsInt64() == http.StatusServiceUnavailable {
					count += point.Count
				}
			}
		}
	}
	return count
}
