// IPC Client - Connects to Rust backend via TCP
// Production-ready JSON-RPC implementation

package ipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

type Client struct {
	conn     net.Conn
	addr     string
	mu       sync.Mutex
	reqID    uint64
	pending  map[uint64]chan *Response
	pendingMu sync.Mutex
}

type Request struct {
	ID     uint64                 `json:"id"`
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
}

type Response struct {
	ID      uint64                 `json:"id"`
	Success bool                   `json:"success"`
	Result  map[string]interface{} `json:"result,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

func NewClient(addr string) (*Client, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to backend: %w", err)
	}

	client := &Client{
		conn:    conn,
		addr:    addr,
		pending: make(map[uint64]chan *Response),
	}

	// Start response reader
	go client.readResponses()

	return client, nil
}

func (c *Client) readResponses() {
	scanner := bufio.NewScanner(c.conn)
	for scanner.Scan() {
		var resp Response
		if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
			continue
		}

		c.pendingMu.Lock()
		ch, ok := c.pending[resp.ID]
		if ok {
			delete(c.pending, resp.ID)
		}
		c.pendingMu.Unlock()

		if ok {
			ch <- &resp
			close(ch)
		}
	}
}

func (c *Client) Call(method string, params map[string]interface{}) (*Response, error) {
	c.mu.Lock()
	c.reqID++
	reqID := c.reqID
	c.mu.Unlock()

	req := Request{
		ID:     reqID,
		Method: method,
		Params: params,
	}

	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	// Create response channel
	respCh := make(chan *Response, 1)
	c.pendingMu.Lock()
	c.pending[reqID] = respCh
	c.pendingMu.Unlock()

	// Send request
	c.mu.Lock()
	_, err = c.conn.Write(append(data, '\n'))
	c.mu.Unlock()
	if err != nil {
		c.pendingMu.Lock()
		delete(c.pending, reqID)
		c.pendingMu.Unlock()
		return nil, err
	}

	// Wait for response with timeout
	select {
	case resp := <-respCh:
		return resp, nil
	case <-time.After(10 * time.Second):
		c.pendingMu.Lock()
		delete(c.pending, reqID)
		c.pendingMu.Unlock()
		return nil, fmt.Errorf("request timeout")
	}
}

// Backend API methods

func (c *Client) EncryptData(data []byte, mode string) ([]byte, error) {
	resp, err := c.Call("encrypt_data", map[string]interface{}{
		"data": data,
		"mode": mode,
	})
	if err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, fmt.Errorf("encryption failed: %s", resp.Error)
	}

	encrypted, ok := resp.Result["encrypted"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid response format")
	}

	return []byte(encrypted), nil
}

func (c *Client) DecryptData(data []byte, mode string) ([]byte, error) {
	resp, err := c.Call("decrypt_data", map[string]interface{}{
		"data": data,
		"mode": mode,
	})
	if err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, fmt.Errorf("decryption failed: %s", resp.Error)
	}

	decrypted, ok := resp.Result["decrypted"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid response format")
	}

	return []byte(decrypted), nil
}

func (c *Client) AllocateGhostBuffer(size uint64) (uint64, error) {
	resp, err := c.Call("allocate_ghost_buffer", map[string]interface{}{
		"size": size,
	})
	if err != nil {
		return 0, err
	}
	if !resp.Success {
		return 0, fmt.Errorf("allocation failed: %s", resp.Error)
	}

	bufferID, ok := resp.Result["buffer_id"].(float64)
	if !ok {
		return 0, fmt.Errorf("invalid response format")
	}

	return uint64(bufferID), nil
}

func (c *Client) FreeGhostBuffer(bufferID uint64) error {
	resp, err := c.Call("free_ghost_buffer", map[string]interface{}{
		"buffer_id": bufferID,
	})
	if err != nil {
		return err
	}
	if !resp.Success {
		return fmt.Errorf("free failed: %s", resp.Error)
	}
	return nil
}

func (c *Client) GetBufferAddress(bufferID uint64) (uint64, error) {
	resp, err := c.Call("get_buffer_address", map[string]interface{}{
		"buffer_id": bufferID,
	})
	if err != nil {
		return 0, err
	}
	if !resp.Success {
		return 0, fmt.Errorf("get address failed: %s", resp.Error)
	}

	address, ok := resp.Result["address"].(float64)
	if !ok {
		return 0, fmt.Errorf("invalid response format")
	}

	return uint64(address), nil
}

func (c *Client) SendMessageToFrontend(message map[string]interface{}) error {
	resp, err := c.Call("send_to_frontend", map[string]interface{}{
		"message": message,
	})
	if err != nil {
		return err
	}
	if !resp.Success {
		return fmt.Errorf("send failed: %s", resp.Error)
	}
	return nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}
