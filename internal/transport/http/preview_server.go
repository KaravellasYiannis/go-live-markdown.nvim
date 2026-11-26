package httpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go-live-markdown/internal/contracts"

	"github.com/gorilla/websocket"
)

type renderPayload struct {
	html     string
	toc      []contracts.TOCItem
	filename string
}

type PreviewServer struct {
	addr  string
	shell string

	started bool
	server  *http.Server

	OnGoToLine       func(contracts.GoToLineMessage)
	OnToggleCheckbox func(contracts.ToggleCheckboxMessage)
	browserInbound   chan []byte

	updates    chan renderPayload
	cursors    chan contracts.CursorMessage
	register   chan *websocket.Conn
	unregister chan *websocket.Conn
	stopLoop   chan struct{}

	upgrader websocket.Upgrader
}

func NewPreviewServer(shell string) *PreviewServer {
	return &PreviewServer{
		shell: shell,

		browserInbound: make(chan []byte, 64),
		updates:        make(chan renderPayload, 8),
		cursors:        make(chan contracts.CursorMessage, 32),
		register:       make(chan *websocket.Conn),
		unregister:     make(chan *websocket.Conn),
		stopLoop:       make(chan struct{}),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

func (m *PreviewServer) URL() string {
	return "http://" + m.addr
}

func (m *PreviewServer) StartOrUpdate(fragment string, toc []contracts.TOCItem, path string) error {
	if !m.started {
		mux := http.NewServeMux()
		mux.HandleFunc("/", m.handleIndex)
		mux.HandleFunc("/ws", m.handleWS)
		mux.HandleFunc("/@mdfs/", m.handleAsset)

		const host = "127.0.0.1"
		listener, err := net.Listen("tcp", host+":7777")
		if err != nil {
			listener, err = net.Listen("tcp", host+":0")
			if err != nil {
				return fmt.Errorf("failed to start preview server: %w", err)
			}
		}
		m.addr = listener.Addr().String()
		m.server = &http.Server{Addr: m.addr, Handler: mux}
		m.started = true

		go m.runLoop()
		go func() {
			if err := m.server.Serve(listener); err != nil && err != http.ErrServerClosed {
				_ = listener.Close()
			}
		}()
	}

	filename := filepath.Base(path)
	m.updates <- renderPayload{html: fragment, toc: toc, filename: filename}
	return nil
}

func (m *PreviewServer) UpdateCursor(msg contracts.CursorMessage) error {
	if !m.started {
		return nil
	}

	msg.Type = contracts.MessageTypeCursor
	m.cursors <- msg
	return nil
}

func (m *PreviewServer) Stop() error {
	if !m.started || m.server == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err := m.server.Shutdown(ctx)

	close(m.stopLoop)

	m.started = false
	m.server = nil
	return err
}

func (m *PreviewServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(m.shell))
}

func (m *PreviewServer) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := m.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	m.register <- conn
	defer func() {
		m.unregister <- conn
	}()

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		m.browserInbound <- msg
	}
}

func (m *PreviewServer) SetGoToLineHandler(fn func(contracts.GoToLineMessage)) {
	m.OnGoToLine = fn
}

func (m *PreviewServer) SetToggleCheckboxHandler(fn func(contracts.ToggleCheckboxMessage)) {
	m.OnToggleCheckbox = fn
}

func (m *PreviewServer) handleAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := strings.TrimPrefix(r.URL.Path, "/@mdfs/")
	if id == "" {
		http.NotFound(w, r)
		return
	}

	decoded, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	assetPath := filepath.Clean(string(decoded))
	if assetPath == "." || !filepath.IsAbs(assetPath) {
		http.NotFound(w, r)
		return
	}

	info, err := os.Stat(assetPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	http.ServeFile(w, r, assetPath)
}

func (m *PreviewServer) runLoop() {
	var conn *websocket.Conn

	lastRender := contracts.RenderMessage{Type: contracts.MessageTypeRender}
	lastCursor := contracts.CursorMessage{Type: contracts.MessageTypeCursor}
	haveCursor := false

	for {
		select {
		case update := <-m.updates:
			lastRender.Rev++
			lastRender.HTML = update.html
			lastRender.TOC = update.toc
			lastRender.Filename = update.filename

			if conn == nil {
				continue
			}

			if !writeJSONOrClose(conn, lastRender) {
				conn = nil
				continue
			}

			if haveCursor {
				lastCursor.Rev = lastRender.Rev
				if !writeJSONOrClose(conn, lastCursor) {
					conn = nil
				}
			}

		case cursor := <-m.cursors:
			lastCursor = cursor
			haveCursor = true

			if conn == nil || lastRender.Rev == 0 {
				continue
			}

			lastCursor.Rev = lastRender.Rev
			if !writeJSONOrClose(conn, lastCursor) {
				conn = nil
			}

		case c := <-m.register:
			if conn != nil {
				_ = conn.Close()
			}
			conn = c

			if !writeJSONOrClose(conn, lastRender) {
				conn = nil
				continue
			}

			if haveCursor && lastRender.Rev > 0 {
				lastCursor.Rev = lastRender.Rev
				if !writeJSONOrClose(conn, lastCursor) {
					conn = nil
				}
			}

		case c := <-m.unregister:
			if conn == c {
				_ = conn.Close()
				conn = nil
			}

		case raw := <-m.browserInbound:
			var envelope contracts.IncomingMessage
			if err := json.Unmarshal(raw, &envelope); err != nil {
				continue
			}
			switch envelope.Type {
			case contracts.MessageTypeGoToLine:
				var msg contracts.GoToLineMessage
				if err := json.Unmarshal(raw, &msg); err != nil {
					continue
				}
				if m.OnGoToLine != nil {
					m.OnGoToLine(msg)
				}
			case contracts.MessageTypeToggleCheckbox:
				var msg contracts.ToggleCheckboxMessage
				if err := json.Unmarshal(raw, &msg); err != nil {
					continue
				}
				if msg.Rev != lastRender.Rev {
					continue
				}
				if m.OnToggleCheckbox != nil {
					m.OnToggleCheckbox(msg)
				}
			}

		case <-m.stopLoop:
			if conn != nil {
				_ = conn.Close()
				conn = nil
			}
			return
		}
	}
}

func writeJSONOrClose(conn *websocket.Conn, v any) bool {
	if err := conn.WriteJSON(v); err != nil {
		_ = conn.Close()
		return false
	}
	return true
}
