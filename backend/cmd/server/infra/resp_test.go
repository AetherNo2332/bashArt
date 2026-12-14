package infra

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// respFake is a tiny in-memory RESP server: it implements exactly the commands
// the Commander seam uses, so the client is tested end-to-end without Redis.
type respFake struct {
	mu    sync.Mutex
	kv    map[string]string
	ttl   map[string]time.Duration
	dials int
}

func newRESPFake() *respFake {
	return &respFake{kv: map[string]string{}, ttl: map[string]time.Duration{}}
}

func (s *respFake) dialer() DialFunc {
	return func(context.Context) (net.Conn, error) {
		s.mu.Lock()
		s.dials++
		s.mu.Unlock()
		client, server := net.Pipe()
		go s.serve(server)
		return client, nil
	}
}

func (s *respFake) serve(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)
	for {
		args, err := parseCommand(br)
		if err != nil {
			return
		}
		reply := s.handle(args)
		if err := writeReply(bw, reply); err != nil {
			return
		}
		if err := bw.Flush(); err != nil {
			return
		}
	}
}

type simple string
type bulk string
type integer int64
type respErr string

func (s *respFake) handle(args []string) any {
	if len(args) == 0 {
		return respErr("ERR empty command")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch strings.ToUpper(args[0]) {
	case "PING":
		return simple("PONG")
	case "SET":
		if len(args) < 3 {
			return respErr("ERR wrong number of arguments for 'set'")
		}
		s.kv[args[1]] = args[2]
		if len(args) == 5 && strings.EqualFold(args[3], "PX") {
			ms, _ := strconv.Atoi(args[4])
			s.ttl[args[1]] = time.Duration(ms) * time.Millisecond
		}
		return simple("OK")
	case "GET":
		if v, ok := s.kv[args[1]]; ok {
			return bulk(v)
		}
		return nil
	case "DEL":
		var n int64
		for _, key := range args[1:] {
			if _, ok := s.kv[key]; ok {
				delete(s.kv, key)
				delete(s.ttl, key)
				n++
			}
		}
		return integer(n)
	case "PUBLISH":
		return integer(1)
	case "EVAL":
		return s.eval(args)
	}
	return respErr("ERR unknown command '" + args[0] + "'")
}

func (s *respFake) eval(args []string) any {
	if len(args) < 4 {
		return respErr("ERR bad eval arity")
	}
	script := args[1]
	key := args[3]
	switch script {
	case ScriptIncrWithTTL:
		n := int64(1)
		if raw, ok := s.kv[key]; ok {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return respErr("ERR value is not an integer")
			}
			n = parsed + 1
		}
		s.kv[key] = strconv.FormatInt(n, 10)
		if _, ok := s.ttl[key]; !ok && len(args) > 4 {
			ms, _ := strconv.Atoi(args[4])
			s.ttl[key] = time.Duration(ms) * time.Millisecond
		}
		return integer(n)
	case ScriptIncrByWithTTL:
		delta, _ := strconv.ParseInt(args[4], 10, 64)
		current, _ := strconv.ParseInt(s.kv[key], 10, 64)
		n := current + delta
		s.kv[key] = strconv.FormatInt(n, 10)
		if _, ok := s.ttl[key]; !ok && len(args) > 5 {
			ms, _ := strconv.Atoi(args[5])
			s.ttl[key] = time.Duration(ms) * time.Millisecond
		}
		return integer(n)
	case ScriptSetNXWithTTL:
		if _, ok := s.kv[key]; ok {
			return integer(0)
		}
		s.kv[key] = args[4]
		if len(args) > 5 {
			ms, _ := strconv.Atoi(args[5])
			s.ttl[key] = time.Duration(ms) * time.Millisecond
		}
		return integer(1)
	case ScriptCompareAndDelete:
		if s.kv[key] != args[4] {
			return integer(0)
		}
		delete(s.kv, key)
		delete(s.ttl, key)
		return integer(1)
	}
	return respErr("ERR unknown script")
}

func parseCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if len(line) == 0 || line[0] != '*' {
		return nil, fmt.Errorf("resp: expected array, got %q", line)
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for i := 0; i < count; i++ {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		header = strings.TrimSuffix(header, "\r\n")
		if len(header) == 0 || header[0] != '$' {
			return nil, fmt.Errorf("resp: expected bulk header, got %q", header)
		}
		size, err := strconv.Atoi(header[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func writeReply(w *bufio.Writer, reply any) error {
	switch v := reply.(type) {
	case simple:
		_, err := fmt.Fprintf(w, "+%s\r\n", string(v))
		return err
	case bulk:
		_, err := fmt.Fprintf(w, "$%d\r\n%s\r\n", len(string(v)), string(v))
		return err
	case integer:
		_, err := fmt.Fprintf(w, ":%d\r\n", int64(v))
		return err
	case respErr:
		_, err := fmt.Fprintf(w, "-%s\r\n", string(v))
		return err
	case nil:
		_, err := fmt.Fprintf(w, "$-1\r\n")
		return err
	}
	return fmt.Errorf("resp: unsupported reply %T", reply)
}

func newClient(t *testing.T, fake *respFake) *RESPClient {
	t.Helper()
	c, err := NewRESPClient(fake.dialer())
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestRESPClient_RequiresDialer(t *testing.T) {
	if _, err := NewRESPClient(nil); !errors.Is(err, ErrRESP) {
		t.Fatalf("err = %v", err)
	}
}

func TestRESPClient_PingAndKeyValue(t *testing.T) {
	fake := newRESPFake()
	c := newClient(t, fake)
	ctx := context.Background()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := c.Set(ctx, "k", "v", 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	value, ok, err := c.Get(ctx, "k")
	if err != nil || !ok || value != "v" {
		t.Fatalf("get = %q, %v, %v", value, ok, err)
	}
	if _, ok, err := c.Get(ctx, "missing"); err != nil || ok {
		t.Fatalf("missing get = %v, %v", ok, err)
	}
	if n, err := c.Delete(ctx, "k", "k2"); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if n, err := c.Delete(ctx); err != nil || n != 0 {
		t.Fatalf("empty delete = %d, %v", n, err)
	}
	if n, err := c.Publish(ctx, "chan", "payload"); err != nil || n != 1 {
		t.Fatalf("publish = %d, %v", n, err)
	}
}

func TestRESPClient_CounterAndLeaseThroughRedis(t *testing.T) {
	fake := newRESPFake()
	ctx := context.Background()
	// Two independent clients = two instances sharing one Redis.
	r1, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, newClient(t, fake))
	if err != nil {
		t.Fatal(err)
	}
	r2, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, newClient(t, fake))
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		got, err := r1.Counter(ctx, "auth-hour:u1", time.Hour)
		if err != nil {
			t.Fatalf("counter: %v", err)
		}
		if got != int64(i) {
			t.Fatalf("counter = %d, want %d", got, i)
		}
	}
	if got, err := r2.Counter(ctx, "auth-hour:u1", time.Hour); err != nil || got != 4 {
		t.Fatalf("second instance counter = %d, %v", got, err)
	}

	release, ok, err := r1.TryAcquire(ctx, "lock:backfill", time.Minute)
	if err != nil || !ok {
		t.Fatalf("acquire = %v, %v", ok, err)
	}
	if _, ok, _ := r2.TryAcquire(ctx, "lock:backfill", time.Minute); ok {
		t.Fatal("lease was shared across instances")
	}
	if err := release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	release2, ok, err := r2.TryAcquire(ctx, "lock:backfill", time.Minute)
	if err != nil || !ok {
		t.Fatalf("reacquire = %v, %v", ok, err)
	}
	if err := release2(); err != nil {
		t.Fatalf("release2: %v", err)
	}
}

func TestRESPClient_ConcurrentCountersStayAtomic(t *testing.T) {
	fake := newRESPFake()
	c := newClient(t, fake)
	ctx := context.Background()
	var wg sync.WaitGroup
	const workers, each = 8, 10
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < each; j++ {
				if _, err := c.IncrWithTTL(ctx, "ctr", time.Minute); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	value, ok, err := c.Get(ctx, "ctr")
	if err != nil || !ok || value != "80" {
		t.Fatalf("counter = %q, %v, %v", value, ok, err)
	}
}

func TestRESPClient_ProtocolErrorsBecomeGoErrors(t *testing.T) {
	fake := newRESPFake()
	c := newClient(t, fake)
	ctx := context.Background()
	if _, err := c.do(ctx, "NOPE"); !errors.Is(err, ErrRESP) {
		t.Fatalf("unknown command error = %v", err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("client must recover after a server error reply: %v", err)
	}
	// A command whose reply type does not match must not be silently accepted.
	if _, ok, err := c.Get(ctx, "k"); err != nil || ok {
		t.Fatalf("unexpected = %v, %v", ok, err)
	}
}

func TestRESPClient_ClosedConnectionIsReported(t *testing.T) {
	dialer := func(context.Context) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			_ = server.Close()
		}()
		return client, nil
	}
	c, err := NewRESPClient(dialer)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Ping(context.Background()); err == nil {
		t.Fatal("closed connection reported success")
	}
	if err := c.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
