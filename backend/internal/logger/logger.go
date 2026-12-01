package logger

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/lmittmann/tint"
)

var (
	// Logger is the global logger instance
	Logger *slog.Logger
)

// Config holds the configuration for the logger
type Config struct {
	// Level can be "debug", "info", "warn", "error"
	Level string
	// Format can be "json" or "text"
	Format string
	// Output is the writer to send logs to (defaults to os.Stdout)
	Output io.Writer
	// Service is the name of the service using the logger
	Service string
}

// Initialize sets up the global logger with the provided configuration
func Initialize(cfg Config) {
	// Set default output
	if cfg.Output == nil {
		cfg.Output = os.Stdout
	}

	// Parse log level
	var level slog.Level
	switch cfg.Level {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	// Create handler based on format
	var handler slog.Handler
	if cfg.Format == "json" {
		// For JSON format, remove timestamp to keep logs clean
		replaceTimeWithNull := func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				return slog.Attr{} // Return an empty attribute to remove the timestamp
			}
			return a
		}

		opts := &slog.HandlerOptions{
			Level:       level,
			ReplaceAttr: replaceTimeWithNull,
		}
		handler = slog.NewJSONHandler(cfg.Output, opts)
	} else {
		// For text format, use tint for colorized output
		//handler = tint.NewHandler(cfg.Output, &tint.Options{
		//	Level:      level,
		//	TimeFormat: time.Kitchen, // "3:04PM" format
		//	NoColor:    false,        // Enable colors if terminal supports it
		//})
		handler = tint.NewHandler(cfg.Output, &tint.Options{
			Level:   level,
			NoColor: false,
			ReplaceAttr: func(groups []string, logAttr slog.Attr) slog.Attr {
				if logAttr.Key == slog.TimeKey && len(groups) == 0 {
					return slog.Attr{}
				}
				if logAttr.Key == "service" {
					return slog.Attr{}
				}
				return logAttr
			},
		})
	}

	// Create logger with service attribute
	Logger = slog.New(handler).With("service", cfg.Service)

	// Set as default logger
	slog.SetDefault(Logger)
}

// WithContext returns a logger with values from context
func WithContext(ctx context.Context) *slog.Logger {
	if Logger == nil {
		Logger = slog.Default()
	}
	return Logger
}

// Debug logs at debug level
func Debug(msg string, args ...any) {
	if Logger == nil {
		Logger = slog.Default()
	}
	Logger.Debug(msg, args...)
}

// Info logs at info level
func Info(msg string, args ...any) {
	if Logger == nil {
		Logger = slog.Default()
	}
	Logger.Info(msg, args...)
}

// Warn logs at warn level
func Warn(msg string, args ...any) {
	if Logger == nil {
		Logger = slog.Default()
	}
	Logger.Warn(msg, args...)
}

// Error logs at error level
func Error(msg string, args ...any) {
	if Logger == nil {
		Logger = slog.Default()
	}
	Logger.Error(msg, args...)
}

// With returns a logger with the given attributes
func With(args ...any) *slog.Logger {
	if Logger == nil {
		Logger = slog.Default()
	}
	return Logger.With(args...)
}
