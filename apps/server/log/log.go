package log

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"phytomni-server/utils"

	"github.com/spf13/viper"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

type Config struct {
	Development bool `json:"development" mapstructure:"development"`

	Level string `json:"level" mapstructure:"level"`

	Outputs []string `json:"outputs" mapstructure:"outputs"`

	MaxSize int `json:"max_size" mapstructure:"max_size"`

	MaxAge int `json:"max_age" mapstructure:"max_age"`

	MaxBackups int `json:"max_backups" mapstructure:"max_backups"`
}

var (
	logger        *zap.Logger
	loggerMu      sync.Mutex
	loggerClosers []io.Closer

	stdout = filepath.Base(os.Stdout.Name())

	stderr = filepath.Base(os.Stderr.Name())

	defaultMaxSize = 1 << 9
)

func init() {
	logger, _ = zap.NewDevelopment()
}

func InitFromViper() error {
	loggerMu.Lock()
	defer loggerMu.Unlock()

	var config Config
	if err := viper.UnmarshalKey("log", &config); err != nil {
		return err
	}

	maxSize := config.MaxSize
	if maxSize == 0 {
		maxSize = defaultMaxSize
	}

	var enableLevel zapcore.Level
	switch config.Level {

	case "debug":
		enableLevel = zap.DebugLevel

	case "info":
		enableLevel = zap.InfoLevel

	case "warn":
		enableLevel = zap.WarnLevel

	case "error":
		enableLevel = zap.ErrorLevel
	}

	levelEnabler := zap.LevelEnablerFunc(func(level zapcore.Level) bool {
		return level >= enableLevel
	})

	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05")

	cores := make([]zapcore.Core, 0)
	closers := make([]io.Closer, 0)
	for _, outPath := range config.Outputs {
		switch outPath {

		case stdout:
			stdoutEncoder := zapcore.NewConsoleEncoder(encoderConfig)
			cores = append(cores, zapcore.NewCore(stdoutEncoder, zapcore.Lock(os.Stdout), levelEnabler))

		case stderr:
			stderrEncoder := zapcore.NewConsoleEncoder(encoderConfig)
			cores = append(cores, zapcore.NewCore(stderrEncoder, zapcore.Lock(os.Stdout), levelEnabler))

		default:

			lumberjackWriter := &lumberjack.Logger{
				Filename:   outPath,
				MaxSize:    maxSize,
				MaxAge:     config.MaxAge,
				MaxBackups: config.MaxBackups,
				LocalTime:  true,
				Compress:   true,
			}

			fileEncoder := zapcore.NewJSONEncoder(encoderConfig)
			cores = append(cores, zapcore.NewCore(fileEncoder, zapcore.AddSync(lumberjackWriter), levelEnabler))
			closers = append(closers, lumberjackWriter)
		}
	}

	options := make([]zap.Option, 0)
	options = append(options, zap.AddCaller())

	previousLogger := logger
	previousClosers := loggerClosers
	logger = zap.New(zapcore.NewTee(cores...), options...)
	loggerClosers = closers
	if previousLogger != nil {
		_ = previousLogger.Sync()
	}
	var closeErr error
	for _, closer := range previousClosers {
		closeErr = errors.Join(closeErr, closer.Close())
	}
	return closeErr
}

func Logger() *zap.Logger {
	loggerMu.Lock()
	defer loggerMu.Unlock()
	return logger
}

// ReplaceLoggerForTest swaps the process logger for a test observer.
// The caller must restore via the returned function.
func ReplaceLoggerForTest(next *zap.Logger) func() {
	loggerMu.Lock()
	defer loggerMu.Unlock()
	previous := logger
	logger = next
	return func() {
		loggerMu.Lock()
		defer loggerMu.Unlock()
		if logger == next {
			logger = previous
		}
	}
}

func Flush() {
	loggerMu.Lock()
	defer loggerMu.Unlock()
	_ = logger.Sync()
}

func Sugar() *zap.SugaredLogger {
	return Logger().Sugar()
}

func SugarContext(ctx context.Context) *zap.SugaredLogger {
	requestID, _ := utils.RequestID(ctx)
	return Sugar().With("request_id", requestID)
}
