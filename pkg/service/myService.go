// Copyright (c) 2023 AccelByte Inc. All Rights Reserved.
// This is licensed software from AccelByte Inc, for limitations
// and restrictions contact your company contract manager.

package service

import (
	"context"
	"strings"

	pb "extend-log-streaming/pkg/pb"
	"extend-log-streaming/pkg/logwriter"

	"github.com/sirupsen/logrus"
)

type MyServiceServerImpl struct {
	pb.UnimplementedServiceServer
	logWriter *logwriter.LogWriter
	logger    *logrus.Logger
}

func NewMyServiceServer(logWriter *logwriter.LogWriter, logger *logrus.Logger) *MyServiceServerImpl {
	return &MyServiceServerImpl{
		logWriter: logWriter,
		logger:    logger,
	}
}

func (s *MyServiceServerImpl) Echo(ctx context.Context, req *pb.EchoRequest) (*pb.EchoResponse, error) {
	s.logger.Infof("Echo: Received message: %s", req.Message)

	// Determine log level from request
	level := logwriter.LogLevelInfo
	switch strings.ToLower(req.Level) {
	case "debug":
		level = logwriter.LogLevelDebug
	case "info":
		level = logwriter.LogLevelInfo
	case "warn", "warning":
		level = logwriter.LogLevelWarn
	case "error":
		level = logwriter.LogLevelError
	}

	// Create log entry
	entry := &logwriter.LogEntry{
		Level:    level,
		Message:  req.Message,
		Source:   "echo-service",
		Metadata: req.Metadata,
	}

	// Write to rotating log file
	err := s.logWriter.Write(entry)
	if err != nil {
		s.logger.Errorf("Echo: Failed to write log: %v", err)
		return &pb.EchoResponse{
			Message: req.Message,
			LogId:   "",
			Logged:  false,
		}, nil
	}

	s.logger.Infof("Echo: Logged message with ID: %s", entry.ID)

	return &pb.EchoResponse{
		Message: req.Message,
		LogId:   entry.ID,
		Logged:  true,
	}, nil
}
