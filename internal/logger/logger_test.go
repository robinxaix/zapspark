package logger_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/robinxaix/zapspark/internal/logger"
)

func TestInit_JSONFormat(t *testing.T) {
	var buf bytes.Buffer
	logger.Init("info", "json", &buf)

	slog.Info("test message", "key", "value")

	output := buf.String()
	if !strings.Contains(output, "test message") {
		t.Errorf("expected 'test message' in output, got: %s", output)
	}
	if !strings.Contains(output, `"level":"INFO"`) && !strings.Contains(output, `"msg":"test message"`) {
		t.Errorf("expected JSON format, got: %s", output)
	}
}

func TestInit_TextFormat(t *testing.T) {
	var buf bytes.Buffer
	logger.Init("debug", "text", &buf)

	slog.Debug("debug message")

	output := buf.String()
	if !strings.Contains(output, "DEBUG") && !strings.Contains(output, "debug message") {
		t.Errorf("expected DEBUG level in output, got: %s", output)
	}
}

func TestInit_ErrorLevel(t *testing.T) {
	var buf bytes.Buffer
	logger.Init("error", "text", &buf)

	slog.Info("this should not appear")
	slog.Error("error message", "code", 500)

	output := buf.String()
	if strings.Contains(output, "this should not appear") {
		t.Errorf("info level should not appear when level is error")
	}
	if !strings.Contains(output, "error message") {
		t.Errorf("expected error message in output, got: %s", output)
	}
}
