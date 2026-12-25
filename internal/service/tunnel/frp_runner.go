package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/fatedier/frp/client"
	"github.com/fatedier/frp/pkg/config/source"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/util/xlog"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

type frpServerConfig struct {
	ServerAddr string `json:"server_addr"`
	ServerPort int    `json:"server_port"`
	AuthToken  string `json:"auth_token"`
	User       string `json:"user"`
}

type frpRunner struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// frpLogKey 是注入 frp 日志的前缀，用来把日志行归属到具体隧道。
func frpLogKey(row model.Tunnel) string {
	return fmt.Sprintf("%s#%d", row.Name, row.ID)
}

// startFRP 启动 FRP 客户端。登录失败时 frp 会直接退出，由这里退避重试，
// 并把每次尝试的结果通过 report 回报给管理器（starting / running / error）。
func startFRP(parent context.Context, row model.Tunnel, log *slog.Logger, report func(state, detail string)) (*frpRunner, error) {
	build, err := newFRPConfigBuilder(row)
	if err != nil {
		return nil, err
	}

	key := frpLogKey(row)
	installFRPLogBridge()

	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})

	go func() {
		defer close(done)
		stopWatch := watchFRPLog(key, func(msg string) {
			if state, detail, ok := frpStateFromLog(msg); ok {
				report(state, detail)
			}
		})
		defer stopWatch()

		backoff := time.Second
		first := true
		for {
			// 首次启动显示「启动中」；重连期间保留上一次的错误信息，避免状态闪烁。
			if first {
				report(stateStarting, "")
				first = false
			}
			common, aggregator, err := build()
			var svr *client.Service
			if err == nil {
				svr, err = client.NewService(client.ServiceOptions{
					Common:                 common,
					ConfigSourceAggregator: aggregator,
				})
			}
			if err == nil {
				xl := xlog.New().AddPrefix(xlog.LogPrefix{Name: "tunnel", Value: key})
				err = svr.Run(xlog.NewContext(ctx, xl))
			}

			if ctx.Err() != nil {
				report(stateStopped, "")
				return
			}
			if err != nil {
				report(stateError, cleanFRPError(err))
				log.Warn("FRP tunnel disconnected, retrying", "tunnel", row.Name, "retry_in", backoff.String(), "error", cleanFRPError(err))
			} else {
				report(stateStopped, "")
			}

			select {
			case <-ctx.Done():
				report(stateStopped, "")
				return
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
	}()

	log.Info("FRP tunnel starting", "tunnel", row.Name, "key", key)
	return &frpRunner{cancel: cancel, done: done}, nil
}

// newFRPConfigBuilder 校验配置并返回每次重连时重建客户端的构造函数。
func newFRPConfigBuilder(row model.Tunnel) (func() (*v1.ClientCommonConfig, *source.Aggregator, error), error) {
	var server frpServerConfig
	if err := json.Unmarshal([]byte(row.ServerCfg), &server); err != nil {
		return nil, fmt.Errorf("decode FRP server config: %w", err)
	}
	if server.ServerAddr == "" {
		return nil, errors.New("FRP server_addr is required")
	}
	if server.ServerPort == 0 {
		server.ServerPort = 7000
	}

	var typed []v1.TypedProxyConfig
	if row.ProxiesCfg != "" {
		if err := json.Unmarshal([]byte(row.ProxiesCfg), &typed); err != nil {
			return nil, fmt.Errorf("decode FRP proxies: %w", err)
		}
	}
	proxyCfgs := make([]v1.ProxyConfigurer, 0, len(typed))
	for _, item := range typed {
		if item.ProxyConfigurer != nil {
			base := item.ProxyConfigurer.GetBaseConfig()
			base.LocalIP = normalizeFRPLocalIP(base.LocalIP)
			proxyCfgs = append(proxyCfgs, item.ProxyConfigurer)
		}
	}

	return func() (*v1.ClientCommonConfig, *source.Aggregator, error) {
		common := &v1.ClientCommonConfig{
			ServerAddr:    server.ServerAddr,
			ServerPort:    server.ServerPort,
			User:          server.User,
			Auth:          v1.AuthClientConfig{Token: server.AuthToken},
			LoginFailExit: boolPtr(true),
		}
		cfgSource := source.NewConfigSource()
		if err := cfgSource.ReplaceAll(proxyCfgs, nil); err != nil {
			return nil, nil, fmt.Errorf("prepare FRP proxies: %w", err)
		}
		return common, source.NewAggregator(cfgSource), nil
	}, nil
}

// cleanFRPError 去掉 frp 附加的 loginFailExit 说明，避免误导为不再重试。
func cleanFRPError(err error) string {
	msg := strings.TrimPrefix(err.Error(), "login to the server failed: ")
	msg = strings.TrimPrefix(msg, "connect to server error: ")
	if i := strings.Index(msg, ". With loginFailExit enabled"); i > 0 {
		msg = msg[:i]
	}
	return strings.TrimSpace(msg)
}

func normalizeFRPLocalIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if strings.HasPrefix(ip, "[") && strings.HasSuffix(ip, "]") {
		inner := ip[1 : len(ip)-1]
		if net.ParseIP(inner) != nil {
			return inner
		}
	}
	return ip
}

func boolPtr(value bool) *bool {
	return &value
}
