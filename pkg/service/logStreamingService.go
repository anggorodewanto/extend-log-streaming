// Copyright (c) 2023 AccelByte Inc. All Rights Reserved.
// This is licensed software from AccelByte Inc, for limitations
// and restrictions contact your company contract manager.

package service

import (
	"context"
	"fmt"

	pb "extend-log-streaming/pkg/pb"
	"extend-log-streaming/pkg/logwriter"

	"github.com/sirupsen/logrus"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// LogStreamingService implements the LogStreamingServiceServer interface
type LogStreamingService struct {
	pb.UnimplementedLogStreamingServiceServer
	logWriter *logwriter.LogWriter
	logger    *logrus.Logger
}

// NewLogStreamingService creates a new LogStreamingService
func NewLogStreamingService(lw *logwriter.LogWriter, logger *logrus.Logger) *LogStreamingService {
	return &LogStreamingService{
		logWriter: lw,
		logger:    logger,
	}
}

// StreamLogs implements the StreamLogs RPC - streams logs in real-time
func (s *LogStreamingService) StreamLogs(req *pb.StreamLogsRequest, stream pb.LogStreamingService_StreamLogsServer) error {
	s.logger.Info("StreamLogs: New streaming connection started")

	// Convert proto log level to internal log level
	minLevel := logwriter.LogLevel(req.MinLevel)

	// If history is requested, send historical logs first
	if req.HistorySeconds > 0 {
		s.logger.Infof("StreamLogs: Sending historical logs from last %d seconds", req.HistorySeconds)

		historicalLogs, err := s.logWriter.GetHistoricalLogs(int(req.HistorySeconds), minLevel, req.SourceFilter)
		if err != nil {
			s.logger.Errorf("StreamLogs: Failed to get historical logs: %v", err)
			// Don't fail, continue with streaming
		} else {
			for _, entry := range historicalLogs {
				pbEntry := convertToPbLogEntry(entry)
				if err := stream.Send(pbEntry); err != nil {
					s.logger.Errorf("StreamLogs: Failed to send historical log entry: %v", err)
					return fmt.Errorf("failed to send historical log entry: %w", err)
				}
			}
			s.logger.Infof("StreamLogs: Sent %d historical log entries", len(historicalLogs))
		}
	}

	// Subscribe to new log entries
	sub, err := s.logWriter.Subscribe(minLevel, req.SourceFilter)
	if err != nil {
		s.logger.Errorf("StreamLogs: Failed to subscribe: %v", err)
		return fmt.Errorf("failed to subscribe to logs: %w", err)
	}
	defer s.logWriter.Unsubscribe(sub.ID)

	s.logger.Infof("StreamLogs: Subscription created with ID %s", sub.ID)

	// Stream logs until client disconnects
	for {
		select {
		case <-stream.Context().Done():
			s.logger.Info("StreamLogs: Client disconnected")
			return stream.Context().Err()
		case entry, ok := <-sub.Channel:
			if !ok {
				s.logger.Info("StreamLogs: Subscription channel closed")
				return nil
			}
			pbEntry := convertToPbLogEntry(entry)
			if err := stream.Send(pbEntry); err != nil {
				s.logger.Errorf("StreamLogs: Failed to send log entry: %v", err)
				return fmt.Errorf("failed to send log entry: %w", err)
			}
		}
	}
}

// GetLogs implements the GetLogs RPC - retrieves logs with pagination
func (s *LogStreamingService) GetLogs(ctx context.Context, req *pb.GetLogsRequest) (*pb.GetLogsResponse, error) {
	s.logger.Info("GetLogs: Retrieving logs")

	// Convert proto log level to internal log level
	minLevel := logwriter.LogLevel(req.MinLevel)

	// Convert timestamps
	var startTime, endTime = req.StartTime.AsTime(), req.EndTime.AsTime()
	if req.StartTime == nil {
		startTime = startTime.UTC()
	}
	if req.EndTime == nil {
		endTime = endTime.UTC()
	}

	// Get logs from writer
	entries, nextCursor, totalCount, hasMore, err := s.logWriter.GetLogs(
		minLevel,
		req.SourceFilter,
		startTime,
		endTime,
		int(req.Limit),
		req.Cursor,
		req.Search,
	)
	if err != nil {
		s.logger.Errorf("GetLogs: Failed to get logs: %v", err)
		return nil, fmt.Errorf("failed to get logs: %w", err)
	}

	// Convert to proto entries
	pbEntries := make([]*pb.LogEntry, len(entries))
	for i, entry := range entries {
		pbEntries[i] = convertToPbLogEntry(entry)
	}

	s.logger.Infof("GetLogs: Returning %d entries (total: %d, hasMore: %v)", len(pbEntries), totalCount, hasMore)

	return &pb.GetLogsResponse{
		Entries:    pbEntries,
		NextCursor: nextCursor,
		TotalCount: totalCount,
		HasMore:    hasMore,
	}, nil
}

// WriteSampleLog implements the WriteSampleLog RPC - writes a sample log entry for testing
func (s *LogStreamingService) WriteSampleLog(ctx context.Context, req *pb.WriteSampleLogRequest) (*pb.WriteSampleLogResponse, error) {
	s.logger.Infof("WriteSampleLog: Writing sample log with level %v", req.Level)

	// Set default source if not provided
	source := req.Source
	if source == "" {
		source = "sample"
	}

	// Create log entry
	entry := &logwriter.LogEntry{
		Level:    logwriter.LogLevel(req.Level),
		Message:  req.Message,
		Source:   source,
		Metadata: req.Metadata,
	}

	// Write log entry
	if err := s.logWriter.Write(entry); err != nil {
		s.logger.Errorf("WriteSampleLog: Failed to write log: %v", err)
		return &pb.WriteSampleLogResponse{
			Success: false,
		}, fmt.Errorf("failed to write log: %w", err)
	}

	s.logger.Infof("WriteSampleLog: Successfully wrote log entry with ID %s", entry.ID)

	return &pb.WriteSampleLogResponse{
		Entry:   convertToPbLogEntry(entry),
		Success: true,
	}, nil
}

// convertToPbLogEntry converts internal LogEntry to protobuf LogEntry
func convertToPbLogEntry(entry *logwriter.LogEntry) *pb.LogEntry {
	return &pb.LogEntry{
		Id:        entry.ID,
		Timestamp: timestamppb.New(entry.Timestamp),
		Level:     pb.LogLevel(entry.Level),
		Message:   entry.Message,
		Metadata:  entry.Metadata,
		Source:    entry.Source,
	}
}

// GetLogWriter returns the log writer instance for external access
func (s *LogStreamingService) GetLogWriter() *logwriter.LogWriter {
	return s.logWriter
}
