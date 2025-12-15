// Copyright (c) 2023 AccelByte Inc. All Rights Reserved.
// This is licensed software from AccelByte Inc, for limitations
// and restrictions contact your company contract manager.

package logwriter

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gopkg.in/natefinch/lumberjack.v2"
)

// LogLevel represents the severity level of a log entry
type LogLevel int32

const (
	LogLevelUnspecified LogLevel = 0
	LogLevelDebug       LogLevel = 1
	LogLevelInfo        LogLevel = 2
	LogLevelWarn        LogLevel = 3
	LogLevelError       LogLevel = 4
)

func (l LogLevel) String() string {
	switch l {
	case LogLevelDebug:
		return "DEBUG"
	case LogLevelInfo:
		return "INFO"
	case LogLevelWarn:
		return "WARN"
	case LogLevelError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// LogEntry represents a single log entry stored in JSON format
type LogEntry struct {
	ID        string            `json:"id"`
	Timestamp time.Time         `json:"timestamp"`
	Level     LogLevel          `json:"level"`
	Message   string            `json:"message"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	Source    string            `json:"source,omitempty"`
}

// Subscriber represents a subscriber to log events
type Subscriber struct {
	ID       string
	Channel  chan *LogEntry
	MinLevel LogLevel
	Source   string
}

// LogWriter manages writing logs to a rotating file and streaming to subscribers
type LogWriter struct {
	mu          sync.RWMutex
	logger      *lumberjack.Logger
	logPath     string
	subscribers map[string]*Subscriber
	closed      bool
}

// Config holds configuration for the LogWriter
type Config struct {
	// LogPath is the path to the log file
	LogPath string
	// MaxSizeMB is the maximum size in megabytes before rotation
	MaxSizeMB int
	// MaxBackups is the maximum number of old log files to retain
	MaxBackups int
	// MaxAgeDays is the maximum number of days to retain old log files
	MaxAgeDays int
	// Compress determines if rotated log files should be compressed
	Compress bool
}

// DefaultConfig returns a default configuration
func DefaultConfig() *Config {
	return &Config{
		LogPath:    "/var/log/app/app.log",
		MaxSizeMB:  10,
		MaxBackups: 5,
		MaxAgeDays: 7,
		Compress:   true,
	}
}

// New creates a new LogWriter with the given configuration
func New(cfg *Config) (*LogWriter, error) {
	if cfg == nil {
		cfg = DefaultConfig()
	}

	// Ensure log directory exists
	logDir := filepath.Dir(cfg.LogPath)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create log directory: %w", err)
	}

	logger := &lumberjack.Logger{
		Filename:   cfg.LogPath,
		MaxSize:    cfg.MaxSizeMB,
		MaxBackups: cfg.MaxBackups,
		MaxAge:     cfg.MaxAgeDays,
		Compress:   cfg.Compress,
		LocalTime:  true,
	}

	return &LogWriter{
		logger:      logger,
		logPath:     cfg.LogPath,
		subscribers: make(map[string]*Subscriber),
	}, nil
}

// Write writes a log entry to the file and notifies subscribers
func (w *LogWriter) Write(entry *LogEntry) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return fmt.Errorf("log writer is closed")
	}

	// Generate ID if not set
	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}

	// Set timestamp if not set
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now()
	}

	// Marshal to JSON
	data, err := json.Marshal(entry)
	if err != nil {
		w.mu.Unlock()
		return fmt.Errorf("failed to marshal log entry: %w", err)
	}

	// Write to file with newline
	if _, err := w.logger.Write(append(data, '\n')); err != nil {
		w.mu.Unlock()
		return fmt.Errorf("failed to write log entry: %w", err)
	}

	// Get subscribers to notify
	subscribers := make([]*Subscriber, 0, len(w.subscribers))
	for _, sub := range w.subscribers {
		if entry.Level >= sub.MinLevel {
			if sub.Source == "" || sub.Source == entry.Source {
				subscribers = append(subscribers, sub)
			}
		}
	}
	w.mu.Unlock()

	// Notify subscribers (non-blocking)
	for _, sub := range subscribers {
		select {
		case sub.Channel <- entry:
		default:
			// Channel full, skip this entry for this subscriber
		}
	}

	return nil
}

// WriteLog is a convenience method to write a log with level, message, and optional metadata
func (w *LogWriter) WriteLog(level LogLevel, message string, source string, metadata map[string]string) error {
	entry := &LogEntry{
		Level:    level,
		Message:  message,
		Source:   source,
		Metadata: metadata,
	}
	return w.Write(entry)
}

// Debug writes a debug log
func (w *LogWriter) Debug(message string, source string) error {
	return w.WriteLog(LogLevelDebug, message, source, nil)
}

// Info writes an info log
func (w *LogWriter) Info(message string, source string) error {
	return w.WriteLog(LogLevelInfo, message, source, nil)
}

// Warn writes a warning log
func (w *LogWriter) Warn(message string, source string) error {
	return w.WriteLog(LogLevelWarn, message, source, nil)
}

// Error writes an error log
func (w *LogWriter) Error(message string, source string) error {
	return w.WriteLog(LogLevelError, message, source, nil)
}

// Subscribe creates a new subscription to log events
func (w *LogWriter) Subscribe(minLevel LogLevel, sourceFilter string) (*Subscriber, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil, fmt.Errorf("log writer is closed")
	}

	sub := &Subscriber{
		ID:       uuid.New().String(),
		Channel:  make(chan *LogEntry, 100),
		MinLevel: minLevel,
		Source:   sourceFilter,
	}

	w.subscribers[sub.ID] = sub
	return sub, nil
}

// Unsubscribe removes a subscription
func (w *LogWriter) Unsubscribe(subID string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if sub, ok := w.subscribers[subID]; ok {
		close(sub.Channel)
		delete(w.subscribers, subID)
	}
}

// GetLogs retrieves log entries with filtering and pagination
func (w *LogWriter) GetLogs(minLevel LogLevel, sourceFilter string, startTime, endTime time.Time, limit int, cursor string, search string) ([]*LogEntry, string, int64, bool, error) {
	w.mu.RLock()
	logPath := w.logPath
	w.mu.RUnlock()

	// Default limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	// Read log files
	entries, err := w.readLogFiles(logPath, minLevel, sourceFilter, startTime, endTime, search)
	if err != nil {
		return nil, "", 0, false, err
	}

	totalCount := int64(len(entries))

	// Handle cursor-based pagination
	startIndex := 0
	if cursor != "" {
		for i, entry := range entries {
			if entry.ID == cursor {
				startIndex = i + 1
				break
			}
		}
	}

	// Apply pagination
	if startIndex >= len(entries) {
		return []*LogEntry{}, "", totalCount, false, nil
	}

	endIndex := startIndex + limit
	hasMore := false
	if endIndex >= len(entries) {
		endIndex = len(entries)
	} else {
		hasMore = true
	}

	result := entries[startIndex:endIndex]

	// Get next cursor
	nextCursor := ""
	if hasMore && len(result) > 0 {
		nextCursor = result[len(result)-1].ID
	}

	return result, nextCursor, totalCount, hasMore, nil
}

// readLogFiles reads and parses log entries from log files
func (w *LogWriter) readLogFiles(logPath string, minLevel LogLevel, sourceFilter string, startTime, endTime time.Time, search string) ([]*LogEntry, error) {
	var entries []*LogEntry

	// Read main log file
	mainEntries, err := w.readSingleLogFile(logPath, minLevel, sourceFilter, startTime, endTime, search)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	entries = append(entries, mainEntries...)

	// Read rotated log files
	dir := filepath.Dir(logPath)
	base := filepath.Base(logPath)
	pattern := base + "-*"

	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return nil, fmt.Errorf("failed to glob rotated log files: %w", err)
	}

	for _, match := range matches {
		// Skip compressed files for now (could add decompression support)
		if strings.HasSuffix(match, ".gz") {
			continue
		}

		rotatedEntries, err := w.readSingleLogFile(match, minLevel, sourceFilter, startTime, endTime, search)
		if err != nil {
			continue // Skip files that can't be read
		}
		entries = append(entries, rotatedEntries...)
	}

	return entries, nil
}

// readSingleLogFile reads and parses entries from a single log file
func (w *LogWriter) readSingleLogFile(path string, minLevel LogLevel, sourceFilter string, startTime, endTime time.Time, search string) ([]*LogEntry, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var entries []*LogEntry
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB buffer for long lines

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		var entry LogEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue // Skip malformed lines
		}

		// Apply filters
		if minLevel > 0 && entry.Level < minLevel {
			continue
		}

		if sourceFilter != "" && entry.Source != sourceFilter {
			continue
		}

		if !startTime.IsZero() && entry.Timestamp.Before(startTime) {
			continue
		}

		if !endTime.IsZero() && entry.Timestamp.After(endTime) {
			continue
		}

		if search != "" && !strings.Contains(strings.ToLower(entry.Message), strings.ToLower(search)) {
			continue
		}

		entries = append(entries, &entry)
	}

	if err := scanner.Err(); err != nil {
		return entries, err
	}

	return entries, nil
}

// GetHistoricalLogs retrieves logs from the last N seconds
func (w *LogWriter) GetHistoricalLogs(seconds int, minLevel LogLevel, sourceFilter string) ([]*LogEntry, error) {
	startTime := time.Now().Add(-time.Duration(seconds) * time.Second)
	entries, _, _, _, err := w.GetLogs(minLevel, sourceFilter, startTime, time.Time{}, 0, "", "")
	return entries, err
}

// LogPath returns the path to the current log file
func (w *LogWriter) LogPath() string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.logPath
}

// Close closes the log writer and all subscribers
func (w *LogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil
	}

	w.closed = true

	// Close all subscriber channels
	for _, sub := range w.subscribers {
		close(sub.Channel)
	}
	w.subscribers = make(map[string]*Subscriber)

	return w.logger.Close()
}
