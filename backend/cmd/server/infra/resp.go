package infra

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// DialFunc opens one Redis connection. It is injected so production dials TCP
// while tests drive an in-memory net.Pipe server.
type DialFunc func(ctx context.Context) (net.Conn, error)

// RESPClient is a small, dependency-free RESP2 client implementing exactly the
// Commander surface. One mutex serialises round-trips on one connection: the
// capability side never blocks on Redis for long, and a second connection pool is
// a Slice 2 concern.
type RESPClient struct {
	dial DialFunc
	mu   sync.Mutex
	conn net.Conn
	br   *bufio.Reader
	bw   *bufio.Writer
}

// ErrRESP is the protocol error family.
var ErrRESP = errors.New("infra: redis protocol")

// Compile-time proof that the client satisfies the semantic seam.
var _ Commander = (*RESPClient)(nil)

// NewRESPClient validates the dialer. Authentication is the caller's job: build
// the dialer with AUTH/SELECT already applied, or wrap the client.
func NewRESPClient(dial DialFunc) (*RESPClient, error) {
	if dial == nil {
		return nil, fmt.Errorf("%w: DialFunc is nil", ErrRESP)
	}
	return &RESPClient{dial: dial}, nil
}

// Close drops the connection.
func (c *RESPClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dropLocked()
}

func (c *RESPClient) dropLocked() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn, c.br, c.bw = nil, nil, nil
	return err
}

// IncrWithTTL runs ScriptIncrWithTTL.
func (c *RESPClient) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	reply, err := c.do(ctx, "EVAL", ScriptIncrWithTTL, "1", key, strconv.FormatInt(ttl.Milliseconds(), 10))
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("%w: INCR reply %T", ErrRESP, reply)
	}
	return n, nil
}

// IncrByWithTTL runs ScriptIncrByWithTTL (byte counters, quota windows).
func (c *RESPClient) IncrByWithTTL(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	reply, err := c.do(ctx, "EVAL", ScriptIncrByWithTTL, "1", key, strconv.FormatInt(delta, 10), strconv.FormatInt(ttl.Milliseconds(), 10))
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("%w: INCRBY reply %T", ErrRESP, reply)
	}
	return n, nil
}

// SetNXWithTTL runs ScriptSetNXWithTTL.
func (c *RESPClient) SetNXWithTTL(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	reply, err := c.do(ctx, "EVAL", ScriptSetNXWithTTL, "1", key, value, strconv.FormatInt(ttl.Milliseconds(), 10))
	if err != nil {
		return false, err
	}
	n, ok := reply.(int64)
	if !ok {
		return false, fmt.Errorf("%w: SET NX reply %T", ErrRESP, reply)
	}
	return n == 1, nil
}

// CompareAndDelete runs ScriptCompareAndDelete.
func (c *RESPClient) CompareAndDelete(ctx context.Context, key, value string) (bool, error) {
	reply, err := c.do(ctx, "EVAL", ScriptCompareAndDelete, "1", key, value)
	if err != nil {
		return false, err
	}
	n, ok := reply.(int64)
	if !ok {
		return false, fmt.Errorf("%w: DEL reply %T", ErrRESP, reply)
	}
	return n == 1, nil
}

// Get returns ("",false,nil) for a missing key.
func (c *RESPClient) Get(ctx context.Context, key string) (string, bool, error) {
	reply, err := c.do(ctx, "GET", key)
	if err != nil {
		return "", false, err
	}
	if reply == nil {
		return "", false, nil
	}
	s, ok := reply.(string)
	if !ok {
		return "", false, fmt.Errorf("%w: GET reply %T", ErrRESP, reply)
	}
	return s, true, nil
}

// Set writes a value with an optional TTL.
func (c *RESPClient) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	var err error
	if ttl > 0 {
		_, err = c.do(ctx, "SET", key, value, "PX", strconv.FormatInt(ttl.Milliseconds(), 10))
		return err
	}
	_, err = c.do(ctx, "SET", key, value)
	return err
}

// Delete removes keys and reports how many existed.
func (c *RESPClient) Delete(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	args := append([]string{"DEL"}, keys...)
	reply, err := c.do(ctx, args...)
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("%w: DEL reply %T", ErrRESP, reply)
	}
	return n, nil
}

// Publish sends a message on a channel.
func (c *RESPClient) Publish(ctx context.Context, channel, payload string) (int64, error) {
	reply, err := c.do(ctx, "PUBLISH", channel, payload)
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("%w: PUBLISH reply %T", ErrRESP, reply)
	}
	return n, nil
}

// Ping is the liveness probe used at startup.
func (c *RESPClient) Ping(ctx context.Context) error {
	reply, err := c.do(ctx, "PING")
	if err != nil {
		return err
	}
	if s, ok := reply.(string); !ok || s != "PONG" {
		return fmt.Errorf("%w: unexpected PING reply %v", ErrRESP, reply)
	}
	return nil
}

// Info returns the raw INFO reply of the server, clients, memory and stats
// sections. It is a read-only diagnostic command: the projection onto typed
// fields belongs to the observability capability, so this adapter runs exactly
// one command and returns its text.
func (c *RESPClient) Info(ctx context.Context) (string, error) {
	reply, err := c.do(ctx, "INFO", "server", "clients", "memory", "stats")
	if err != nil {
		return "", err
	}
	text, ok := reply.(string)
	if !ok {
		return "", fmt.Errorf("%w: INFO reply %T", ErrRESP, reply)
	}
	return text, nil
}

// DBSize returns the number of keys in the configured logical database. It is a
// read-only diagnostic command used by the administrator runtime surface; the
// projection belongs to the observability capability.
func (c *RESPClient) DBSize(ctx context.Context) (int64, error) {
	reply, err := c.do(ctx, "DBSIZE")
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("%w: DBSIZE reply %T", ErrRESP, reply)
	}
	return n, nil
}

// do writes one command and reads exactly one reply. A broken connection is
// dropped and reported, never retried: replaying INCR/EVAL blindly would break
// the counter contract.
func (c *RESPClient) do(ctx context.Context, args ...string) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureLocked(ctx); err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	}
	if err := writeCommand(c.bw, args); err != nil {
		_ = c.dropLocked()
		return nil, fmt.Errorf("%w: write: %v", ErrRESP, err)
	}
	reply, err := readReply(c.br)
	if err != nil {
		_ = c.dropLocked()
		return nil, err
	}
	return reply, nil
}

func (c *RESPClient) ensureLocked(ctx context.Context) error {
	if c.conn != nil {
		return nil
	}
	conn, err := c.dial(ctx)
	if err != nil {
		return fmt.Errorf("%w: dial: %v", ErrRESP, err)
	}
	c.conn = conn
	c.br = bufio.NewReader(conn)
	c.bw = bufio.NewWriter(conn)
	return nil
}

func writeCommand(w *bufio.Writer, args []string) error {
	if _, err := fmt.Fprintf(w, "*%d\r\n", len(args)); err != nil {
		return err
	}
	for _, arg := range args {
		if _, err := fmt.Fprintf(w, "$%d\r\n%s\r\n", len(arg), arg); err != nil {
			return err
		}
	}
	return w.Flush()
}

// readReply parses one RESP2 reply. Inline errors become Go errors so callers
// never match on strings.
func readReply(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("%w: read: %v", ErrRESP, err)
	}
	if len(line) < 3 {
		return nil, fmt.Errorf("%w: short reply %q", ErrRESP, line)
	}
	body := line[1 : len(line)-2]
	switch line[0] {
	case '+':
		return body, nil
	case '-':
		return nil, fmt.Errorf("%w: %s", ErrRESP, body)
	case ':':
		n, err := strconv.ParseInt(body, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: integer %q", ErrRESP, body)
		}
		return n, nil
	case '$':
		size, err := strconv.Atoi(body)
		if err != nil {
			return nil, fmt.Errorf("%w: bulk size %q", ErrRESP, body)
		}
		if size < 0 {
			return nil, nil
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, fmt.Errorf("%w: bulk body: %v", ErrRESP, err)
		}
		return string(buf[:size]), nil
	case '*':
		count, err := strconv.Atoi(body)
		if err != nil {
			return nil, fmt.Errorf("%w: array size %q", ErrRESP, body)
		}
		if count < 0 {
			return nil, nil
		}
		out := make([]any, 0, count)
		for i := 0; i < count; i++ {
			item, err := readReply(r)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: unknown prefix %q", ErrRESP, line[0])
}

// TCPDial returns a DialFunc for a host:port Redis.
func TCPDial(addr string, timeout time.Duration) DialFunc {
	return func(ctx context.Context) (net.Conn, error) {
		d := net.Dialer{Timeout: timeout}
		return d.DialContext(ctx, "tcp", addr)
	}
}

// NewRESPClientFromConfig builds the production client, applying AUTH and SELECT
// on every new connection while it is still owned by the dialer.
func NewRESPClientFromConfig(cfg RedisConfig) (*RESPClient, error) {
	if cfg.Addr == "" {
		return nil, fmt.Errorf("%w: Redis.Addr is required", ErrInvalidRedis)
	}
	timeout := cfg.DialTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	base := TCPDial(cfg.Addr, timeout)
	dial := base
	if cfg.Password != "" || cfg.DB != 0 {
		dial = func(ctx context.Context) (net.Conn, error) {
			conn, err := base(ctx)
			if err != nil {
				return nil, err
			}
			if err := handshake(ctx, conn, cfg); err != nil {
				_ = conn.Close()
				return nil, err
			}
			return conn, nil
		}
	}
	return NewRESPClient(dial)
}

// handshake performs AUTH/SELECT before the pool takes ownership of the conn.
// Reading exactly one reply leaves no buffered bytes behind for the client.
func handshake(ctx context.Context, conn net.Conn, cfg RedisConfig) error {
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	}
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)
	if cfg.Password != "" {
		args := []string{"AUTH", cfg.Password}
		if cfg.Username != "" {
			args = []string{"AUTH", cfg.Username, cfg.Password}
		}
		if err := writeCommand(bw, args); err != nil {
			return fmt.Errorf("%w: auth write: %v", ErrRESP, err)
		}
		if _, err := readReply(br); err != nil {
			return fmt.Errorf("%w: auth: %v", ErrRESP, err)
		}
	}
	if cfg.DB != 0 {
		if err := writeCommand(bw, []string{"SELECT", strconv.Itoa(cfg.DB)}); err != nil {
			return fmt.Errorf("%w: select write: %v", ErrRESP, err)
		}
		if _, err := readReply(br); err != nil {
			return fmt.Errorf("%w: select: %v", ErrRESP, err)
		}
	}
	return nil
}
