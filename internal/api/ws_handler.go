package api

import (
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/logger"
)

var logUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin:     sameOrigin,
}

type wsMessage struct {
	Type    string         `json:"type"`
	Entries []logger.Entry `json:"entries,omitempty"`
	Entry   *logger.Entry  `json:"entry,omitempty"`
}

func (s *Server) logStream(c *echo.Context) error {
	conn, err := logUpgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	if err := conn.WriteJSON(wsMessage{Type: "snapshot", Entries: s.logs.Snapshot()}); err != nil {
		return nil
	}
	entries, cancel := s.logs.Subscribe(64)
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
		case entry, ok := <-entries:
			if !ok {
				return nil
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(wsMessage{Type: "log", Entry: &entry}); err != nil {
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
