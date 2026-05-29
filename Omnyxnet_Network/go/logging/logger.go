package logging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"sync"
	"time"
)

const (
	// CorrelationIDKey is the context key for correlation ID
	CorrelationIDKey = "correlation_id"
)

// LogLevel represents logging severity
type LogLevel int

const (
	LevelDebug LogLevel = iota
	LevelInfo
	LevelWarn
	LevelError
)

// Logger provides structured logging
type Logger struct {
	level         LogLevel
	correlationID string
	logger        *log.Logger
	mu            sync.RWMutex
}

// correlationIDPool generates short correlation IDs
var correlationIDPool = &sync.Pool{
	New: func() interface{} {
		b := make([]byte, 8)
		return &b
	},
}

// GenerateCorrelationID generates a new unique correlation ID
func GenerateCorrelationID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		// Fallback to time-based ID if random fails
		return fmt.Sprintf("corr-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(bytes)
}

// NewLogger creates a new logger instance
func NewLogger(level LogLevel) *Logger {
	return &Logger{
		level:  level,
		logger: log.New(os.Stdout, "", 0),
	}
}

// WithCorrelationID creates a logger with correlation ID for tracing
func (l *Logger) WithCorrelationID(id string) *Logger {
	l.mu.Lock()
	defer l.mu.Unlock()
	return &Logger{
		level:         l.level,
		correlationID: id,
		logger:        l.logger,
	}
}

// GetCorrelationID returns the current correlation ID
func (l *Logger) GetCorrelationID() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.correlationID
}

// WithContext creates a logger with correlation ID from context
func (l *Logger) WithContext(ctx context.Context) *Logger {
	if corrID, ok := ctx.Value(CorrelationIDKey).(string); ok && corrID != "" {
		return l.WithCorrelationID(corrID)
	}
	return l
}

// ContextWithCorrelationID adds correlation ID to existing context
func ContextWithCorrelationID(ctx context.Context, corrID string) context.Context {
	if corrID == "" {
		corrID = GenerateCorrelationID()
	}
	return context.WithValue(ctx, CorrelationIDKey, corrID)
}

// ContextWithExistingCorrelationID creates a new context with an existing correlation ID
func ContextWithExistingCorrelationID(ctx context.Context, correlationID string) context.Context {
	return context.WithValue(ctx, CorrelationIDKey, correlationID)
}

// GetCorrelationIDFromContext retrieves correlation ID from context
func GetCorrelationIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(CorrelationIDKey).(string); ok {
		return id
	}
	return ""
}

// Debug logs debug-level message
func (l *Logger) Debug(msg string, fields ...interface{}) {
	if l.level <= LevelDebug {
		l.log("DEBUG", msg, fields...)
	}
}

// Info logs info-level message
func (l *Logger) Info(msg string, fields ...interface{}) {
	if l.level <= LevelInfo {
		l.log("INFO", msg, fields...)
	}
}

// Warn logs warning-level message
func (l *Logger) Warn(msg string, fields ...interface{}) {
	if l.level <= LevelWarn {
		l.log("WARN", msg, fields...)
	}
}

// Error logs error-level message
func (l *Logger) Error(msg string, fields ...interface{}) {
	if l.level <= LevelError {
		l.log("ERROR", msg, fields...)
	}
}

func (l *Logger) log(level, msg string, fields ...interface{}) {
	timestamp := time.Now().Format(time.RFC3339)

	logMsg := fmt.Sprintf("[%s] %s %s", timestamp, level, msg)

	if l.correlationID != "" {
		logMsg += fmt.Sprintf(" correlation_id=%s", l.correlationID)
	}

	if len(fields) > 0 {
		for i := 0; i < len(fields); i += 2 {
			if i+1 < len(fields) {
				logMsg += fmt.Sprintf(" %v=%v", fields[i], fields[i+1])
			}
		}
	}

	l.logger.Println(logMsg)
}

// Global logger instance
var globalLogger = NewLogger(LevelInfo)
var loggerPool = sync.Pool{
	New: func() interface{} {
		return &Logger{
			level:  LevelInfo,
			logger: log.New(os.Stdout, "", 0),
		}
	},
}

// GetLoggerFromContext creates a logger with correlation ID from context
func GetLoggerFromContext(ctx context.Context, level LogLevel) *Logger {
	logger := loggerPool.Get().(*Logger)
	logger.level = level
	logger.logger = log.New(os.Stdout, "", 0)

	if correlationID := GetCorrelationIDFromContext(ctx); correlationID != "" {
		logger.correlationID = correlationID
	}

	return logger
}

// ReturnLogger returns a logger to the pool
func ReturnLogger(logger *Logger) {
	logger.correlationID = ""
	loggerPool.Put(logger)
}

// SetGlobalLevel sets the global log level
func SetGlobalLevel(level LogLevel) {
	globalLogger.level = level
}

// Debug logs at debug level using global logger
func Debug(msg string, fields ...interface{}) {
	globalLogger.Debug(msg, fields...)
}

// Info logs at info level using global logger
func Info(msg string, fields ...interface{}) {
	globalLogger.Info(msg, fields...)
}

// Warn logs at warn level using global logger
func Warn(msg string, fields ...interface{}) {
	globalLogger.Warn(msg, fields...)
}

// Error logs at error level using global logger
func Error(msg string, fields ...interface{}) {
	globalLogger.Error(msg, fields...)
}
