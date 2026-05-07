package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// testUnaryHandler is a simple handler for testing interceptors.
var testUnaryHandler grpc.UnaryHandler = func(ctx context.Context, req interface{}) (interface{}, error) {
	return "ok", nil
}

var testFailingHandler grpc.UnaryHandler = func(ctx context.Context, req interface{}) (interface{}, error) {
	return nil, errors.New("simulated failure")
}

var testPanicHandler grpc.UnaryHandler = func(ctx context.Context, req interface{}) (interface{}, error) {
	panic("boom")
}

func TestGrpcAuthInterceptor_NoAuthRequired(t *testing.T) {
	interceptor := GrpcAuthInterceptor(nil)
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcAuthInterceptor_EmptyKeys(t *testing.T) {
	interceptor := GrpcAuthInterceptor([]string{""})
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcAuthInterceptor_MissingKey(t *testing.T) {
	interceptor := GrpcAuthInterceptor([]string{"secret-key"})

	_, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err == nil {
		t.Fatal("expected error")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("expected Unauthenticated, got %v", status.Code(err))
	}
}

func TestGrpcAuthInterceptor_ValidKey(t *testing.T) {
	interceptor := GrpcAuthInterceptor([]string{"secret-key"})

	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-api-key", "secret-key"))
	resp, err := interceptor(ctx, "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcAuthInterceptor_BearerToken(t *testing.T) {
	interceptor := GrpcAuthInterceptor([]string{"token-123"})

	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("authorization", "Bearer token-123"))
	resp, err := interceptor(ctx, "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcAuthInterceptor_InvalidKey(t *testing.T) {
	interceptor := GrpcAuthInterceptor([]string{"secret-key"})

	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-api-key", "wrong-key"))
	_, err := interceptor(ctx, "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err == nil {
		t.Fatal("expected error")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("expected Unauthenticated, got %v", status.Code(err))
	}
}

func TestGrpcAuthInterceptor_MultipleKeys(t *testing.T) {
	interceptor := GrpcAuthInterceptor([]string{"key-a", "key-b"})

	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-api-key", "key-b"))
	resp, err := interceptor(ctx, "req",
		&grpc.UnaryServerInfo{FullMethod: "/zapfetch.v1.ZapfetchService/Scrape"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error for second key: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcLoggingInterceptor_Success(t *testing.T) {
	interceptor := GrpcLoggingInterceptor()
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Ok"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcLoggingInterceptor_Failure(t *testing.T) {
	interceptor := GrpcLoggingInterceptor()
	_, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Fail"},
		testFailingHandler)
	if err == nil {
		t.Fatal("expected error")
	}
	if err.Error() != "simulated failure" {
		t.Errorf("expected 'simulated failure', got %v", err)
	}
}

func TestGrpcRecoveryInterceptor_NoPanic(t *testing.T) {
	interceptor := GrpcRecoveryInterceptor()
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Ok"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcRecoveryInterceptor_Panic(t *testing.T) {
	interceptor := GrpcRecoveryInterceptor()
	_, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Panic"},
		testPanicHandler)
	if err == nil {
		t.Fatal("expected error after panic")
	}
	if status.Code(err) != codes.Internal {
		t.Errorf("expected Internal, got %v", status.Code(err))
	}
}

func TestGrpcTimeoutInterceptor(t *testing.T) {
	interceptor := GrpcTimeoutInterceptor(5 * time.Second)
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Ok"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcTimeoutInterceptor_Zero(t *testing.T) {
	interceptor := GrpcTimeoutInterceptor(0)
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Ok"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestGrpcTimeoutInterceptor_Negative(t *testing.T) {
	interceptor := GrpcTimeoutInterceptor(-1)
	resp, err := interceptor(context.Background(), "req",
		&grpc.UnaryServerInfo{FullMethod: "/test/Ok"},
		testUnaryHandler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected 'ok', got %v", resp)
	}
}

func TestBuildGrpcInterceptors(t *testing.T) {
	opt := BuildGrpcInterceptors([]string{"key1"}, 10*time.Second)
	_ = opt // verify it's a valid grpc.ServerOption
}

func TestExtractBearer(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"Bearer abc123", "abc123"},
		{"bearer xyz", "xyz"},
		{"BEARER token", "token"},
		{"Bearer  ", ""},
		{"abc123", "abc123"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := extractBearer(tt.input)
			if got != tt.want {
				t.Errorf("extractBearer(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
