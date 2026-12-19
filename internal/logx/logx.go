// Package logx configures the global slog logger with file rotation.
package logx

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/zjb9151/svn-server-next/internal/config"
	"gopkg.in/natefinch/lumberjack.v2"
)

var level = new(slog.LevelVar)

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

// Setup installs the default logger. withStdout also mirrors output to stderr (server mode).
func Setup(c config.LogConfig, withStdout bool) error {
	level.Set(parseLevel(c.Level))
	if err := os.MkdirAll(filepath.Dir(c.File), 0o755); err != nil {
		return err
	}
	var w io.Writer = &lumberjack.Logger{
		Filename:   c.File,
		MaxSize:    c.MaxSizeMB,
		MaxBackups: c.MaxBackups,
		MaxAge:     c.MaxAgeDays,
		Compress:   true,
	}
	if withStdout {
		w = io.MultiWriter(os.Stderr, w)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})))
	return nil
}

// SetLevel changes the level at runtime after the settings page saves.
func SetLevel(s string) { level.Set(parseLevel(s)) }
