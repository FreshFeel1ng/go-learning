// Package debugger drives Delve's Debug Adapter Protocol server so learners can
// set breakpoints, step through Go programs and inspect variables from the web UI.
package debugger

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type dapMessage struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	Command    string          `json:"command,omitempty"`
	RequestSeq int             `json:"request_seq,omitempty"`
	Success    bool            `json:"success,omitempty"`
	Message    string          `json:"message,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
	Event      string          `json:"event,omitempty"`
}

const defaultRequestTimeout = 20 * time.Second

// dapClient is a tiny DAP client over a single TCP connection. Responses are
// matched to requests by sequence number; events are delivered in order to a
// separate processing callback.
type dapClient struct {
	conn    net.Conn
	writeMu sync.Mutex

	mu        sync.Mutex
	seq       int
	pending   map[int]chan *dapMessage
	closed    bool
	closeErr  error
	closeOnce sync.Once

	onEvent func(*dapMessage)
	onClose func(error)
}

func newDAPClient(conn net.Conn, onEvent func(*dapMessage), onClose func(error)) *dapClient {
	c := &dapClient{conn: conn, pending: map[int]chan *dapMessage{}, onEvent: onEvent, onClose: onClose}
	go c.readLoop()
	return c
}

func (c *dapClient) readLoop() {
	reader := bufio.NewReaderSize(c.conn, 64*1024)
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				c.fail(fmt.Errorf("调试器连接已断开: %w", err))
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
				if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
					length = n
				}
			}
		}
		if length < 0 {
			c.fail(errors.New("调试器发送了无效的消息头"))
			return
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(reader, payload); err != nil {
			c.fail(fmt.Errorf("读取调试器消息失败: %w", err))
			return
		}
		var msg dapMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "response":
			c.mu.Lock()
			ch := c.pending[msg.RequestSeq]
			delete(c.pending, msg.RequestSeq)
			c.mu.Unlock()
			if ch != nil {
				ch <- &msg
			}
		case "event":
			if c.onEvent != nil {
				c.onEvent(&msg)
			}
		}
	}
}

func (c *dapClient) fail(err error) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.closeErr = err
		pending := c.pending
		c.pending = map[int]chan *dapMessage{}
		c.mu.Unlock()
		_ = c.conn.Close()
		for _, ch := range pending {
			close(ch)
		}
		if c.onClose != nil {
			c.onClose(err)
		}
	})
}

// Close shuts the connection down locally without invoking onClose logic.
func (c *dapClient) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.closeErr = errors.New("调试会话已结束")
		pending := c.pending
		c.pending = map[int]chan *dapMessage{}
		c.mu.Unlock()
		_ = c.conn.Close()
		for _, ch := range pending {
			close(ch)
		}
	})
}

func (c *dapClient) request(command string, args any, timeout time.Duration) (*dapMessage, error) {
	c.mu.Lock()
	if c.closed {
		err := c.closeErr
		c.mu.Unlock()
		if err == nil {
			err = errors.New("调试会话已结束")
		}
		return nil, err
	}
	c.seq++
	seq := c.seq
	ch := make(chan *dapMessage, 1)
	c.pending[seq] = ch
	c.mu.Unlock()

	remove := func() {
		c.mu.Lock()
		delete(c.pending, seq)
		c.mu.Unlock()
	}

	msg := map[string]any{"seq": seq, "type": "request", "command": command}
	if args != nil {
		msg["arguments"] = args
	}
	data, err := json.Marshal(msg)
	if err != nil {
		remove()
		return nil, err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(data))
	c.writeMu.Lock()
	_, err = c.conn.Write(append([]byte(header), data...))
	c.writeMu.Unlock()
	if err != nil {
		remove()
		return nil, fmt.Errorf("向调试器发送 %s 请求失败: %w", command, err)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case resp, ok := <-ch:
		if !ok || resp == nil {
			c.mu.Lock()
			err := c.closeErr
			c.mu.Unlock()
			if err == nil {
				err = errors.New("调试器连接已断开")
			}
			return nil, err
		}
		return resp, nil
	case <-timer.C:
		remove()
		return nil, fmt.Errorf("调试器响应超时（%s）", command)
	}
}

// call sends a request, converts DAP failures into errors and optionally
// decodes the response body into out.
func (c *dapClient) call(command string, args any, out any) error {
	resp, err := c.request(command, args, defaultRequestTimeout)
	if err != nil {
		return err
	}
	if !resp.Success {
		format := ""
		var eb struct {
			Error struct {
				Format string `json:"format"`
			} `json:"error"`
		}
		if json.Unmarshal(resp.Body, &eb) == nil {
			format = eb.Error.Format
		}
		if format == "" {
			format = resp.Message
		}
		if format == "" {
			format = "调试器拒绝了请求: " + command
		}
		return errors.New(format)
	}
	if out != nil && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, out); err != nil {
			return fmt.Errorf("解析调试器响应失败（%s）: %w", command, err)
		}
	}
	return nil
}
