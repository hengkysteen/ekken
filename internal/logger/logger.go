package logger

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// DevPrintf prints a formatted debug message.
func DevPrintf(format string, args ...interface{}) {
	slog.Debug(fmt.Sprintf(format, args...))
}

// Info logs an informational message.
func Info(msg string, args ...any) {
	slog.Info(msg, args...)
}

// Error logs an error message.
func Error(msg string, args ...any) {
	slog.Error(msg, args...)
}

// Debug logs a debug message.
func Debug(msg string, args ...any) {
	slog.Debug(msg, args...)
}

// Warn logs a warning message.
func Warn(msg string, args ...any) {
	slog.Warn(msg, args...)
}

// CleanHandler is a minimal slog.Handler that writes clean messages to stderr.
type CleanHandler struct {
	level slog.Level
	attrs string
	group string
}

func (h *CleanHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

func (h *CleanHandler) Handle(_ context.Context, r slog.Record) error {
	var message strings.Builder
	message.WriteString(strings.TrimRight(r.Message, "\n"))
	message.WriteString(h.attrs)
	r.Attrs(func(attr slog.Attr) bool {
		writeAttr(&message, h.group, attr)
		return true
	})
	_, err := fmt.Fprintln(os.Stderr, message.String())
	return err
}

func (h *CleanHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	var fields strings.Builder
	fields.WriteString(h.attrs)
	for _, attr := range attrs {
		writeAttr(&fields, h.group, attr)
	}
	next.attrs = fields.String()
	return &next
}

func (h *CleanHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.group += name + "."
	return &next
}

func writeAttr(out *strings.Builder, group string, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return
	}
	if attr.Value.Kind() == slog.KindGroup {
		if attr.Key != "" {
			group += attr.Key + "."
		}
		for _, child := range attr.Value.Group() {
			writeAttr(out, group, child)
		}
		return
	}
	key, value := group+attr.Key, attr.Value.String()
	if key == "" || strings.ContainsAny(key, "\t\r\n =\"") {
		key = strconv.Quote(key)
	}
	if value == "" || strings.ContainsAny(value, "\t\r\n =\"") {
		value = strconv.Quote(value)
	}
	fmt.Fprintf(out, " %s=%s", key, value)
}

// NewCleanLogger returns a slog.Logger configured for console output.
// When verbose is true, it logs at debug level; otherwise error level only.
func NewCleanLogger(verbose bool) *slog.Logger {
	level := slog.LevelError
	if verbose {
		level = slog.LevelDebug
	}
	l := slog.New(&CleanHandler{level: level})
	slog.SetDefault(l)
	return l
}
