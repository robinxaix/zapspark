package api

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// GrpcAuthInterceptor validates API key from gRPC metadata.
// Looks for "x-api-key" or "authorization: Bearer <key>" headers.
// If apiKeys is empty, all requests are allowed.
func GrpcAuthInterceptor(apiKeys []string) grpc.UnaryServerInterceptor {
	keySet := make(map[string]struct{}, len(apiKeys))
	for _, k := range apiKeys {
		if k != "" {
			keySet[k] = struct{}{}
		}
	}
	authRequired := len(keySet) > 0

	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		if !authRequired {
			return handler(ctx, req)
		}

		apiKey := extractAPIKey(ctx)
		if apiKey == "" {
			return nil, status.Error(codes.Unauthenticated, "missing API key")
		}
		if _, ok := keySet[apiKey]; !ok {
			slog.Warn("gRPC auth rejected", "method", info.FullMethod)
			return nil, status.Error(codes.Unauthenticated, "invalid API key")
		}

		return handler(ctx, req)
	}
}

func extractAPIKey(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	if vals := md.Get("x-api-key"); len(vals) > 0 {
		return vals[0]
	}
	if vals := md.Get("authorization"); len(vals) > 0 {
		return extractBearer(vals[0])
	}
	return ""
}

func extractBearer(auth string) string {
	const prefix = "Bearer "
	if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
		return strings.TrimSpace(auth[len(prefix):])
	}
	return auth
}

// GrpcLoggingInterceptor logs request method, duration, and errors.
func GrpcLoggingInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		start := time.Now()
		resp, err := handler(ctx, req)

		attrs := []any{
			"method", info.FullMethod,
			"duration", time.Since(start).String(),
		}
		if err != nil {
			slog.Error("gRPC request failed", append(attrs, "error", err)...)
		} else {
			slog.Debug("gRPC request ok", attrs...)
		}
		return resp, err
	}
}

// GrpcRecoveryInterceptor catches panics and converts them to gRPC errors.
func GrpcRecoveryInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp interface{}, err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("gRPC panic recovered", "method", info.FullMethod, "panic", r)
				err = status.Errorf(codes.Internal, "internal error: %v", r)
			}
		}()
		return handler(ctx, req)
	}
}

// GrpcTimeoutInterceptor applies a per-request deadline.
func GrpcTimeoutInterceptor(timeout time.Duration) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		if timeout <= 0 {
			return handler(ctx, req)
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return handler(ctx, req)
	}
}

// BuildGrpcInterceptors returns the standard interceptor chain (recovery → logging → auth → timeout).
func BuildGrpcInterceptors(apiKeys []string, timeout time.Duration) grpc.ServerOption {
	return grpc.ChainUnaryInterceptor(
		GrpcRecoveryInterceptor(),
		GrpcLoggingInterceptor(),
		GrpcAuthInterceptor(apiKeys),
		GrpcTimeoutInterceptor(timeout),
	)
}
