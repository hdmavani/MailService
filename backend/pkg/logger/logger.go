package logger

import (
	"context"
	"log/slog"
	"os"
)

// Logger wraps slog for consistent logging across the application
type Logger struct {
	*slog.Logger
}

// New creates a new logger instance with the specified level
func New(level string) *Logger {
	var logLevel slog.Level
	switch level {
	case "DEBUG":
		logLevel = slog.LevelDebug
	case "INFO":
		logLevel = slog.LevelInfo
	case "WARN":
		logLevel = slog.LevelWarn
	case "ERROR":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: logLevel,
	}

	// Open log file
	f, err := os.OpenFile("maild.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		panic(err) // Critical error, cannot log without logger
	}

	handler := slog.NewJSONHandler(f, opts)
	return &Logger{slog.New(handler)}
}

// AuditInbound logs inbound email reception with structured data
func (l *Logger) AuditInbound(ctx context.Context, emailID, domain, mailbox, sender string, sizeBytes int64) {
	l.InfoContext(ctx, "inbound email received",
		slog.String("event", "email.inbound"),
		slog.String("email_id", emailID),
		slog.String("domain", domain),
		slog.String("mailbox", mailbox),
		slog.String("sender", sender),
		slog.Int64("size_bytes", sizeBytes),
	)
}

// AuditSecurityViolation logs security violations
func (l *Logger) AuditSecurityViolation(ctx context.Context, violation, reason, remoteAddr string) {
	l.WarnContext(ctx, "security violation",
		slog.String("event", "security.violation"),
		slog.String("violation_type", violation),
		slog.String("reason", reason),
		slog.String("remote_addr", remoteAddr),
	)
}

// AuditAdmin logs an operator action on an account, plan or domain
func (l *Logger) AuditAdmin(ctx context.Context, action, actorID, targetID string) {
	l.InfoContext(ctx, "admin action",
		slog.String("event", "admin."+action),
		slog.String("actor_id", actorID),
		slog.String("target_id", targetID),
	)
}

// AuditAPIAccess logs API access
func (l *Logger) AuditAPIAccess(ctx context.Context, method, path, remoteAddr string, statusCode int) {
	l.InfoContext(ctx, "api access",
		slog.String("event", "api.access"),
		slog.String("method", method),
		slog.String("path", path),
		slog.String("remote_addr", remoteAddr),
		slog.Int("status_code", statusCode),
	)
}

// AuditAgentToken logs the creation or revocation of an agent access token
func (l *Logger) AuditAgentToken(ctx context.Context, action, actorID, tokenID, ownerID string, scopes []string) {
	l.InfoContext(ctx, "agent token "+action,
		slog.String("event", "agent_token."+action),
		slog.String("actor_id", actorID),
		slog.String("token_id", tokenID),
		slog.String("owner_id", ownerID),
		slog.Any("scopes", scopes),
	)
}

// AuditAgentCall logs one tool call made by an agent over MCP
func (l *Logger) AuditAgentCall(ctx context.Context, userID, tokenID, tool string, isError bool) {
	l.InfoContext(ctx, "agent tool call",
		slog.String("event", "agent.tool_call"),
		slog.String("user_id", userID),
		slog.String("token_id", tokenID),
		slog.String("tool", tool),
		slog.Bool("error", isError),
	)
}
