package tunnel

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	frplog "github.com/fatedier/frp/pkg/util/log"
	glog "github.com/fatedier/golib/log"
)

// 隧道运行状态。写入数据库的格式为 "error: <原始报错>"，其余为固定值。
const (
	stateStarting = "starting"
	stateRunning  = "running"
	stateError    = "error"
	stateStopped  = "stopped"
)

// frpLine 解析 frp 默认文本日志：时间 [级别] [调用方] [隧道前缀] 消息。
var frpLine = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} \[[A-Z]\] \[([^\]]*)\] (?:\[([^\]]*)\] )?(.*)$`)

// frpWatchers 按隧道前缀分发 frp 日志，用于把连接结果同步到隧道状态。
var frpWatchers = struct {
	mu sync.RWMutex
	m  map[string]func(string)
}{m: make(map[string]func(string))}

func watchFRPLog(key string, fn func(string)) func() {
	frpWatchers.mu.Lock()
	frpWatchers.m[key] = fn
	frpWatchers.mu.Unlock()
	return func() {
		frpWatchers.mu.Lock()
		delete(frpWatchers.m, key)
		frpWatchers.mu.Unlock()
	}
}

func notifyFRPLog(key, msg string) {
	frpWatchers.mu.RLock()
	fn := frpWatchers.m[key]
	frpWatchers.mu.RUnlock()
	if fn != nil {
		fn(msg)
	}
}

var installFRPLogBridgeOnce sync.Once

// installFRPLogBridge 把 frp 自带日志接到 slog。
// frp 默认直接写 stdout，不经过应用的日志管道，连接失败在日志页里完全看不到。
func installFRPLogBridge() {
	installFRPLogBridgeOnce.Do(func() {
		frplog.Logger = frplog.Logger.WithOptions(glog.WithOutput(frpLogWriter{}))
	})
}

type frpLogWriter struct{}

// Write 满足 io.Writer；正常路径走 WriteLog，这里仅作兜底。
func (w frpLogWriter) Write(p []byte) (int, error) {
	return w.WriteLog(p, glog.InfoLevel, time.Now())
}

// WriteLog 实现 golib/log.Writer，把 frp 日志转成结构化记录。
func (frpLogWriter) WriteLog(p []byte, level glog.Level, _ time.Time) (int, error) {
	line := strings.TrimRight(string(p), "\n")
	caller, key, msg := "", "", line
	if m := frpLine.FindStringSubmatch(line); m != nil {
		caller, key, msg = m[1], m[2], m[3]
	}

	if key != "" {
		notifyFRPLog(key, msg)
	}

	// 每次重试都会打印同一句，属于噪声，不进日志页。
	if strings.Contains(msg, "try to connect to server") {
		return len(p), nil
	}

	attrs := []any{"component", "frp"}
	if caller != "" {
		attrs = append(attrs, "source", caller)
	}
	if key != "" {
		attrs = append(attrs, "tunnel", key)
	}
	slog.Default().Log(context.Background(), slogLevel(level), msg, attrs...)
	return len(p), nil
}

func slogLevel(level glog.Level) slog.Level {
	switch {
	case level >= glog.ErrorLevel:
		return slog.LevelError
	case level >= glog.WarnLevel:
		return slog.LevelWarn
	case level <= glog.DebugLevel:
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// frpStateFromLog 从 frp 日志识别隧道连接结果。
func frpStateFromLog(msg string) (state, detail string, ok bool) {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "login to server success"),
		strings.Contains(lower, "start proxy success"):
		return stateRunning, "", true
	case strings.Contains(lower, "connect to server error"),
		strings.Contains(lower, "login to server failed"):
		return stateError, trimFRPDetail(msg), true
	default:
		return "", "", false
	}
}

// trimFRPDetail 去掉 "connect to server error:" 之类的前缀，只留 frp 的原始报错。
func trimFRPDetail(msg string) string {
	if i := strings.Index(msg, ":"); i >= 0 {
		return strings.TrimSpace(msg[i+1:])
	}
	return strings.TrimSpace(msg)
}
