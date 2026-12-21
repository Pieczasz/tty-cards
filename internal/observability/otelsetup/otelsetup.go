// Package otelsetup installs the OTLP providers, apart from observability so metric callers do not link the SDK.
package otelsetup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/observability"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

const providerShutdownTimeout = 2 * time.Second

func Setup(ctx context.Context, cfg *config.Config) (func(context.Context) error, error) {
	installed := &providerStack{}
	if err := installed.installAll(ctx, cfg); err != nil {
		return nil, errors.Join(err, installed.shutdown(ctx))
	}
	return installed.shutdown, nil
}

type providerStack struct {
	shutdowns []func(context.Context) error
}

func (s *providerStack) installAll(ctx context.Context, cfg *config.Config) error {
	res := newResource(cfg)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	loggerProvider, err := newLoggerProvider(ctx, cfg, res)
	if err != nil {
		return fmt.Errorf("create logger provider: %w", err)
	}
	s.shutdowns = append(s.shutdowns, loggerProvider.Shutdown)
	otel.SetLoggerProvider(loggerProvider)

	tracerProvider, err := newTracerProvider(ctx, cfg, res)
	if err != nil {
		return fmt.Errorf("create tracer provider: %w", err)
	}
	s.shutdowns = append(s.shutdowns, tracerProvider.Shutdown)
	otel.SetTracerProvider(tracerProvider)

	meterProvider, err := newMeterProvider(ctx, cfg, res)
	if err != nil {
		return fmt.Errorf("create meter provider: %w", err)
	}
	s.shutdowns = append(s.shutdowns, meterProvider.Shutdown)
	otel.SetMeterProvider(meterProvider)
	observability.SeedAlertedSeries(ctx)

	if err := runtime.Start(runtime.WithMeterProvider(meterProvider)); err != nil {
		return fmt.Errorf("start runtime metrics: %w", err)
	}
	return nil
}

// Newest first: the meter's final flush feeds the alerts, and the logger outlives the rest to log their failures.
func (s *providerStack) shutdown(ctx context.Context) error {
	var errs error
	for _, shutdownProvider := range slices.Backward(s.shutdowns) {
		providerCtx, cancel := context.WithTimeout(ctx, providerShutdownTimeout)
		errs = errors.Join(errs, shutdownProvider(providerCtx))
		cancel()
	}
	s.shutdowns = nil
	return errs
}

// No service.instance.id: a fresh one per restart would be a new Loki index label and series set every deploy.
func newResource(cfg *config.Config) *resource.Resource {
	base := resource.Default()
	return resource.NewWithAttributes(base.SchemaURL(), append(base.Attributes(),
		semconv.ServiceName("tty-cards-server"),
		semconv.ServiceVersion(cfg.ServiceVersion),
		semconv.DeploymentEnvironmentNameKey.String(cfg.Env),
	)...)
}

func newLoggerProvider(ctx context.Context, cfg *config.Config, res *resource.Resource) (*sdklog.LoggerProvider, error) {
	exporter, err := otlploggrpc.New(ctx, otlploggrpc.WithEndpointURL(cfg.OTelEndpoint))
	if err != nil {
		return nil, fmt.Errorf("create otlp log exporter: %w", err)
	}
	return sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)),
		sdklog.WithResource(res),
	), nil
}

func newTracerProvider(ctx context.Context, cfg *config.Config, res *resource.Resource) (*sdktrace.TracerProvider, error) {
	exporter, err := otlptracegrpc.New(ctx, otlptracegrpc.WithEndpointURL(cfg.OTelEndpoint))
	if err != nil {
		return nil, fmt.Errorf("create otlp trace exporter: %w", err)
	}
	// The sampler is explicit so OTEL_TRACES_SAMPLER, which config.Load never sees, cannot switch tracing off.
	return sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
		sdktrace.WithResource(res),
	), nil
}

func newMeterProvider(ctx context.Context, cfg *config.Config, res *resource.Resource) (*sdkmetric.MeterProvider, error) {
	exporter, err := otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpointURL(cfg.OTelEndpoint))
	if err != nil {
		return nil, fmt.Errorf("create otlp metric exporter: %w", err)
	}
	return sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)),
		sdkmetric.WithResource(res),
	), nil
}
