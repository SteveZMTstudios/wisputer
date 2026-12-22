package server

import (
	"context"
	"encoding/json"
	"time"

	"github.com/coder/websocket"
)

type wsServerMsg struct {
	Type    string `json:"type"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func (s *Server) sendWSJSON(ctx context.Context, ws *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return ws.Write(wctx, websocket.MessageText, b)
}
