package api

import (
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/tunnel"
)

type tunnelStatusMessage struct {
	Type    string               `json:"type"`
	Tunnels []tunnel.StatusEvent `json:"tunnels,omitempty"`
	ID      uint                 `json:"id,omitempty"`
	Status  string               `json:"status,omitempty"`
}

// tunnelStatusStream 推送隧道运行状态：连接时发一次快照，之后按变更实时推送。
func (s *Server) tunnelStatusStream(c *echo.Context) error {
	conn, err := logUpgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	var rows []model.Tunnel
	if err := s.db.Select("id", "status").Find(&rows).Error; err != nil {
		return nil
	}
	snapshot := make([]tunnel.StatusEvent, 0, len(rows))
	for _, row := range rows {
		snapshot = append(snapshot, tunnel.StatusEvent{ID: row.ID, Status: row.Status})
	}
	if err := conn.WriteJSON(tunnelStatusMessage{Type: "snapshot", Tunnels: snapshot}); err != nil {
		return nil
	}

	events, cancel := s.events.Subscribe(bus.TopicTunnelStatus, 32)
	defer cancel()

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
		case event, ok := <-events:
			if !ok {
				return nil
			}
			payload, ok := event.Payload.(tunnel.StatusEvent)
			if !ok {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(tunnelStatusMessage{Type: "status", ID: payload.ID, Status: payload.Status}); err != nil {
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
