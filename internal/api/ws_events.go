package api

import (
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
)

type resourceMessage struct {
	Type     string `json:"type"`
	Resource string `json:"resource"`
}

// resourceStream 把后端的数据变更（CRUD、DDNS 同步、证书状态、备份导入）推给前端，
// 前端收到后静默刷新对应列表，不需要用户手动刷新页面。
func (s *Server) resourceStream(c *echo.Context) error {
	conn, err := logUpgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	merged := make(chan string, 32)
	var cancels []func()

	// 已有的 reload 主题直接映射成资源名；resource.changed 自带资源名。
	for topic, resource := range map[bus.Topic]string{
		bus.TopicGatewayReload: "hosts",
		bus.TopicStreamReload:  "streams",
		bus.TopicCertReload:    "certs",
	} {
		ch, cancel := s.events.Subscribe(topic, 16)
		cancels = append(cancels, cancel)
		go func(events <-chan bus.Event, name string) {
			for range events {
				select {
				case merged <- name:
				default:
				}
			}
		}(ch, resource)
	}

	changed, cancelChanged := s.events.Subscribe(bus.TopicResourceChanged, 16)
	cancels = append(cancels, cancelChanged)
	go func() {
		for event := range changed {
			payload, ok := event.Payload.(bus.ResourceChange)
			if !ok || payload.Resource == "" {
				continue
			}
			select {
			case merged <- payload.Resource:
			default:
			}
		}
	}()

	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-done:
			return nil
		case resource := <-merged:
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(resourceMessage{Type: "invalidate", Resource: resource}); err != nil {
				return nil
			}
		case <-ping.C:
			if !s.wsSessionValid(c) {
				closeExpiredSession(conn)
				return nil
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return nil
			}
		}
	}
}
