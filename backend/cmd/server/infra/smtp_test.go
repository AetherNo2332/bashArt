package infra

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	mailmodel "bashart/backend/foundation/mail"
)

// --- a tiny in-process SMTP server -----------------------------------------
//
// The adapter is exercised over real TCP on 127.0.0.1 with a fake server that
// speaks just enough ESMTP (EHLO/STARTTLS/AUTH PLAIN/MAIL/RCPT/DATA/QUIT) to
// observe the wire form. Nothing in this file reaches the network beyond the
// loopback listener.

type fakeSMTPOptions struct {
	advertiseStartTLS bool
	advertiseAuth     bool
	rejectAuth        bool
	rejectRecipient   bool
	rejectData        bool
	silent            bool // accept, never send a greeting (deadline tests)
	implicitTLS       bool // wrap the accepted connection in TLS before the greeting
	certificate       *tls.Certificate
}

type fakeSMTPMessage struct {
	From string
	To   []string
	Auth string // decoded PLAIN payload: identity NUL username NUL password
	Raw  string // exactly what the DATA phase contained (still dot-stuffed)
	Data string // dot-unstuffed, CRLF line endings
}

type fakeSMTPServer struct {
	t    *testing.T
	ln   net.Listener
	opts fakeSMTPOptions

	mu    sync.Mutex
	msgs  []fakeSMTPMessage
	cmds  []string
	tlsOn bool
	quit  bool
}

func startFakeSMTP(t *testing.T, opts fakeSMTPOptions) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake smtp: %v", err)
	}
	s := &fakeSMTPServer{t: t, ln: ln, opts: opts}
	go s.accept()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *fakeSMTPServer) port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

func (s *fakeSMTPServer) accept() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	tlsActive := false
	if s.opts.implicitTLS {
		if s.opts.certificate == nil {
			return
		}
		tlsConn := tls.Server(conn, &tls.Config{
			Certificates: []tls.Certificate{*s.opts.certificate},
			MinVersion:   tls.VersionTLS12,
		})
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		conn = tlsConn
		tlsActive = true
		s.mu.Lock()
		s.tlsOn = true
		s.mu.Unlock()
	}
	if s.opts.silent {
		// Accept and hold without a greeting: the client has to give up at its
		// context deadline instead of hanging forever.
		_, _ = io.Copy(io.Discard, conn)
		return
	}
	write := func(text string) bool {
		_, err := io.WriteString(conn, text)
		return err == nil
	}
	if !write("220 localhost ESMTP bashart-test\r\n") {
		return
	}
	reader := bufio.NewReader(conn)
	var from string
	var recipients []string
	var auth string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(command)
		s.mu.Lock()
		s.cmds = append(s.cmds, command)
		s.mu.Unlock()
		switch {
		case strings.HasPrefix(upper, "EHLO "):
			extensions := []string{"250-localhost"}
			if s.opts.advertiseStartTLS && !tlsActive {
				extensions = append(extensions, "250-STARTTLS")
			}
			if s.opts.advertiseAuth {
				extensions = append(extensions, "250-AUTH PLAIN")
			}
			extensions = append(extensions, "250 OK")
			if !write(strings.Join(extensions, "\r\n") + "\r\n") {
				return
			}
		case strings.HasPrefix(upper, "HELO "):
			if !write("250 localhost\r\n") {
				return
			}
		case upper == "STARTTLS":
			if !s.opts.advertiseStartTLS || tlsActive || s.opts.certificate == nil {
				if !write("502 5.5.1 STARTTLS not supported\r\n") {
					return
				}
				continue
			}
			s.mu.Lock()
			s.tlsOn = true
			s.mu.Unlock()
			if !write("220 2.0.0 Ready to start TLS\r\n") {
				return
			}
			tlsConn := tls.Server(conn, &tls.Config{
				Certificates: []tls.Certificate{*s.opts.certificate},
				MinVersion:   tls.VersionTLS12,
			})
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			reader = bufio.NewReader(conn)
			tlsActive = true
		case strings.HasPrefix(upper, "AUTH PLAIN "):
			if !s.opts.advertiseAuth {
				if !write("502 5.5.1 AUTH not supported\r\n") {
					return
				}
				continue
			}
			payload, decodeErr := base64.StdEncoding.DecodeString(strings.TrimSpace(command[len("AUTH PLAIN "):]))
			if decodeErr != nil {
				if !write("501 5.5.2 Cannot decode AUTH\r\n") {
					return
				}
				continue
			}
			if s.opts.rejectAuth {
				if !write("535 5.7.8 Authentication credentials invalid\r\n") {
					return
				}
				continue
			}
			auth = string(payload)
			if !write("235 2.7.0 Authentication successful\r\n") {
				return
			}
		case strings.HasPrefix(upper, "AUTH "):
			if !write("504 5.5.4 Unrecognized authentication type\r\n") {
				return
			}
		case strings.HasPrefix(upper, "MAIL FROM:"):
			from = envelopeAddress(command[len("MAIL FROM:"):])
			if !write("250 2.1.0 OK\r\n") {
				return
			}
		case strings.HasPrefix(upper, "RCPT TO:"):
			if s.opts.rejectRecipient {
				if !write("550 5.1.1 No such user\r\n") {
					return
				}
				continue
			}
			recipients = append(recipients, envelopeAddress(command[len("RCPT TO:"):]))
			if !write("250 2.1.5 OK\r\n") {
				return
			}
		case upper == "DATA":
			if s.opts.rejectData {
				if !write("554 5.5.1 Data rejected\r\n") {
					return
				}
				continue
			}
			if !write("354 End data with <CR><LF>.<CR><LF>\r\n") {
				return
			}
			raw, data, ok := readSMTPData(reader)
			if !ok {
				return
			}
			s.mu.Lock()
			s.msgs = append(s.msgs, fakeSMTPMessage{
				From: from,
				To:   append([]string(nil), recipients...),
				Auth: auth,
				Raw:  raw,
				Data: data,
			})
			s.mu.Unlock()
			from, recipients = "", nil
			if !write("250 2.0.0 Message accepted\r\n") {
				return
			}
		case upper == "QUIT":
			s.mu.Lock()
			s.quit = true
			s.mu.Unlock()
			_ = write("221 2.0.0 Bye\r\n")
			return
		default:
			if !write("502 5.5.2 Command not recognized\r\n") {
				return
			}
		}
	}
}

// readSMTPData consumes the DATA payload until the terminating dot line. It
// returns both the raw wire text and the dot-unstuffed text.
func readSMTPData(reader *bufio.Reader) (raw, data string, ok bool) {
	var rawBuf, dataBuf strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", "", false
		}
		if line == ".\r\n" || line == ".\n" {
			return rawBuf.String(), dataBuf.String(), true
		}
		rawBuf.WriteString(line)
		if strings.HasPrefix(line, "..") {
			line = line[1:]
		}
		dataBuf.WriteString(line)
	}
}

func envelopeAddress(rest string) string {
	rest = strings.TrimSpace(rest)
	start := strings.IndexByte(rest, '<')
	end := strings.IndexByte(rest, '>')
	if start >= 0 && end > start {
		return rest[start+1 : end]
	}
	return rest
}

func (s *fakeSMTPServer) delivered() []fakeSMTPMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeSMTPMessage(nil), s.msgs...)
}

func (s *fakeSMTPServer) commandLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.cmds...)
}

func (s *fakeSMTPServer) startedTLS() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tlsOn
}

func (s *fakeSMTPServer) quitted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quit
}

// --- configuration tests ----------------------------------------------------

func TestNewSMTPMailer_AllEmptyIsDisabled(t *testing.T) {
	cases := []struct {
		name string
		cfg  SMTPConfig
	}{
		{"zero value", SMTPConfig{}},
		{"whitespace only", SMTPConfig{Host: "  ", Username: "\t", Password: "   ", From: " "}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mailer, err := NewSMTPMailer(tc.cfg)
			if err != nil {
				t.Fatalf("empty SMTP config must be valid, got error: %v", err)
			}
			if mailer != nil {
				t.Fatalf("empty SMTP config must disable mail, got mailer %+v", mailer)
			}
		})
	}
}

func TestNewSMTPMailer_PartialOrInvalidConfigFailsClosed(t *testing.T) {
	complete := SMTPConfig{Host: "smtp.example.com", Port: 587, From: "noreply@example.com"}
	cases := []struct {
		name string
		cfg  SMTPConfig
	}{
		{"host only", SMTPConfig{Host: "smtp.example.com"}},
		{"host and port without from", SMTPConfig{Host: "smtp.example.com", Port: 587}},
		{"from only", SMTPConfig{From: "noreply@example.com"}},
		{"port only", SMTPConfig{Port: 587}},
		{"username without password", SMTPConfig{Host: "smtp.example.com", Port: 587, From: "noreply@example.com", Username: "user"}},
		{"password without username", SMTPConfig{Host: "smtp.example.com", Port: 587, From: "noreply@example.com", Password: "secret"}},
		{"port zero", SMTPConfig{Host: "smtp.example.com", Port: 0, From: "noreply@example.com"}},
		{"port too large", SMTPConfig{Host: "smtp.example.com", Port: 65536, From: "noreply@example.com"}},
		{"port negative", SMTPConfig{Host: "smtp.example.com", Port: -1, From: "noreply@example.com"}},
		{"from is not an address", SMTPConfig{Host: "smtp.example.com", Port: 587, From: "not-an-address"}},
		{"host contains whitespace", SMTPConfig{Host: "smtp example.com", Port: 587, From: "noreply@example.com"}},
		{"unknown encryption", SMTPConfig{Host: "smtp.example.com", Port: 587, From: "noreply@example.com", Encryption: "bogus"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mailer, err := NewSMTPMailer(tc.cfg)
			if err == nil {
				t.Fatalf("NewSMTPMailer(%+v) succeeded (mailer=%v), want ErrInvalidConfig", tc.cfg, mailer)
			}
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("error = %v, want ErrInvalidConfig", err)
			}
			if mailer != nil {
				t.Fatalf("mailer = %v, want nil on error", mailer)
			}
		})
	}

	// A complete block with no credentials is valid: unauthenticated relay.
	mailer, err := NewSMTPMailer(complete)
	if err != nil || mailer == nil {
		t.Fatalf("complete SMTP config without credentials = (%v, %v), want a mailer", mailer, err)
	}
	// The complete block plus a credential pair is valid too.
	withAuth := complete
	withAuth.Username = "mailer"
	withAuth.Password = "secret"
	if mailer, err := NewSMTPMailer(withAuth); err != nil || mailer == nil {
		t.Fatalf("complete SMTP config with credentials = (%v, %v), want a mailer", mailer, err)
	}
}

// --- send-path tests -------------------------------------------------------

func TestSMTPMailer_SendDeliversPlainTextMessage(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	body := "Your code is 123456.\nLine two.\n.dot-stuffed line"
	if err := mailer.Send(context.Background(), "Alice <alice@example.com>", "Verify your email address", body); err != nil {
		t.Fatalf("Send: %v", err)
	}

	msgs := server.delivered()
	if len(msgs) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(msgs))
	}
	msg := msgs[0]
	if msg.From != "noreply@example.com" {
		t.Fatalf("envelope MAIL FROM = %q, want noreply@example.com", msg.From)
	}
	if len(msg.To) != 1 || msg.To[0] != "alice@example.com" {
		t.Fatalf("envelope RCPT TO = %v, want [alice@example.com]", msg.To)
	}
	if msg.Auth != "" {
		t.Fatalf("unexpected AUTH payload without configured credentials: %q", msg.Auth)
	}

	header, msgBody, ok := strings.Cut(msg.Data, "\r\n\r\n")
	if !ok {
		t.Fatalf("message has no header/body separator: %q", msg.Data)
	}
	for _, want := range []string{
		"From: noreply@example.com",
		"To: alice@example.com",
		"Subject: Verify your email address",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
	} {
		if !strings.Contains(header+"\r\n", want+"\r\n") {
			t.Errorf("header block missing %q:\n%s", want, header)
		}
	}
	wantBody := "Your code is 123456.\r\nLine two.\r\n.dot-stuffed line"
	// SMTP DATA ends with <CRLF>.<CRLF>, so the payload read before the dot line
	// always carries the final CRLF. Compare after removing that terminator.
	if got := strings.TrimSuffix(msgBody, "\r\n"); got != wantBody {
		t.Fatalf("body = %q, want %q", got, wantBody)
	}
	// The dot line must have been dot-stuffed on the wire and restored by the
	// server; this is what keeps a body line from terminating DATA early.
	if !strings.Contains(msg.Raw, "\r\n..dot-stuffed line\r\n") {
		t.Fatalf("raw DATA did not dot-stuff the leading-dot line: %q", msg.Raw)
	}
	if !server.quitted() {
		t.Fatal("client did not finish with QUIT")
	}
	cmds := strings.Join(server.commandLog(), "\n")
	for _, want := range []string{
		"MAIL FROM:<noreply@example.com>",
		"RCPT TO:<alice@example.com>",
		"DATA",
		"QUIT",
	} {
		if !strings.Contains(cmds, want) {
			t.Errorf("command log missing %q:\n%s", want, cmds)
		}
	}
	if strings.Contains(cmds, "AUTH") {
		t.Errorf("client sent AUTH without configured credentials:\n%s", cmds)
	}
}

func TestSMTPMailer_SendEncodesNonASCIISubjectAndKeepsUTF8Body(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	const subject = "验证码 / 请查收"
	const body = "您的验证码是 654321。\n十分钟内有效。"
	if err := mailer.Send(context.Background(), "alice@example.com", subject, body); err != nil {
		t.Fatalf("Send: %v", err)
	}
	msgs := server.delivered()
	if len(msgs) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(msgs))
	}
	header, msgBody, _ := strings.Cut(msgs[0].Data, "\r\n\r\n")
	var subjectHeader string
	for _, line := range strings.Split(header, "\r\n") {
		if rest, ok := strings.CutPrefix(line, "Subject: "); ok {
			subjectHeader = rest
		}
	}
	if subjectHeader == "" {
		t.Fatalf("no Subject header in:\n%s", header)
	}
	if !strings.HasPrefix(subjectHeader, "=?utf-8?q?") {
		t.Fatalf("non-ASCII subject was not RFC 2047 encoded: %q", subjectHeader)
	}
	decoded, err := new(mime.WordDecoder).DecodeHeader(subjectHeader)
	if err != nil {
		t.Fatalf("decode subject header: %v", err)
	}
	if decoded != subject {
		t.Fatalf("decoded subject = %q, want %q", decoded, subject)
	}
	if got := strings.TrimSuffix(msgBody, "\r\n"); got != "您的验证码是 654321。\r\n十分钟内有效。" {
		t.Fatalf("UTF-8 body altered: %q", got)
	}
}

func TestSMTPMailer_SendAuthenticatesWithPlainWhenConfigured(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{advertiseAuth: true})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
		Username: "mailer", Password: "s3cret-password",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	if err := mailer.Send(context.Background(), "alice@example.com", "Your sign-in code", "code: 123456"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	msgs := server.delivered()
	if len(msgs) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(msgs))
	}
	// PLAIN is identity NUL username NUL password (RFC 4616).
	if want := "\x00mailer\x00s3cret-password"; msgs[0].Auth != want {
		t.Fatalf("AUTH payload = %q, want %q", msgs[0].Auth, want)
	}
	if !strings.Contains(strings.Join(server.commandLog(), "\n"), "AUTH PLAIN ") {
		t.Fatalf("command log has no AUTH PLAIN:\n%s", strings.Join(server.commandLog(), "\n"))
	}
}

func TestSMTPMailer_SendFailsWhenCredentialsConfiguredButServerOffersNoAuth(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
		Username: "mailer", Password: "s3cret-password",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	err = mailer.Send(context.Background(), "alice@example.com", "code", "code: 123456")
	if err == nil {
		t.Fatal("Send succeeded against a server without AUTH while credentials are configured")
	}
	if !strings.Contains(err.Error(), "AUTH") {
		t.Fatalf("error = %v, want it to name the missing AUTH capability", err)
	}
	if got := len(server.delivered()); got != 0 {
		t.Fatalf("delivered %d messages after refusing to send unauthenticated credentials", got)
	}
	if cmds := strings.Join(server.commandLog(), "\n"); strings.Contains(cmds, "MAIL FROM") {
		t.Fatalf("client sent MAIL FROM despite missing AUTH:\n%s", cmds)
	}
}

func TestSMTPMailer_SendFailsWhenAuthIsRejected(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{advertiseAuth: true, rejectAuth: true})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
		Username: "mailer", Password: "wrong-password",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	err = mailer.Send(context.Background(), "alice@example.com", "code", "code: 123456")
	if err == nil {
		t.Fatal("Send succeeded although the server rejected AUTH")
	}
	if !strings.Contains(err.Error(), "AUTH") {
		t.Fatalf("error = %v, want the AUTH stage named", err)
	}
	if got := len(server.delivered()); got != 0 {
		t.Fatalf("delivered %d messages after failed AUTH", got)
	}
	if cmds := strings.Join(server.commandLog(), "\n"); strings.Contains(cmds, "MAIL FROM") {
		t.Fatalf("client sent MAIL FROM after failed AUTH:\n%s", cmds)
	}
}

func TestSMTPMailer_SendUpgradesToSTARTTLSWhenAdvertised(t *testing.T) {
	cert, roots := selfSignedSMTPCertificate(t)
	server := startFakeSMTP(t, fakeSMTPOptions{
		advertiseStartTLS: true, advertiseAuth: true, certificate: &cert,
	})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
		Username: "mailer", Password: "s3cret-password",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	mailer.tlsConfig = &tls.Config{
		RootCAs:    roots,
		ServerName: "127.0.0.1",
		MinVersion: tls.VersionTLS12,
	}
	if err := mailer.Send(context.Background(), "alice@example.com", "Your sign-in code", "code: 123456"); err != nil {
		t.Fatalf("Send over STARTTLS: %v", err)
	}
	if !server.startedTLS() {
		t.Fatal("server did not observe STARTTLS; the adapter sent the message in plaintext")
	}
	msgs := server.delivered()
	if len(msgs) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(msgs))
	}
	if want := "\x00mailer\x00s3cret-password"; msgs[0].Auth != want {
		t.Fatalf("AUTH payload over TLS = %q, want %q", msgs[0].Auth, want)
	}
	if !strings.Contains(msgs[0].Data, "Subject: Your sign-in code\r\n") {
		t.Fatalf("message after STARTTLS not delivered intact: %q", msgs[0].Data)
	}
	// STARTTLS must precede AUTH: credentials never leave before the upgrade.
	cmds := strings.Join(server.commandLog(), "\n")
	startTLS := strings.Index(cmds, "STARTTLS")
	authAt := strings.Index(cmds, "AUTH")
	if startTLS < 0 || authAt < 0 || startTLS > authAt {
		t.Fatalf("command order must be STARTTLS then AUTH:\n%s", cmds)
	}
}

func TestSMTPMailer_SendHonorsContextDeadline(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{silent: true})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = mailer.Send(ctx, "alice@example.com", "code", "code: 123456")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Send succeeded against a server that never sent a greeting")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want it to wrap context.DeadlineExceeded", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("Send took %s after a 150ms deadline; it is not honoring ctx", elapsed)
	}
}

func TestSMTPMailer_SendHonorsContextCancellation(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{silent: true})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- mailer.Send(ctx, "alice@example.com", "code", "code: 123456") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Send succeeded against a silent server")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want it to wrap context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Send did not return after its context was cancelled")
	}
}

func TestSMTPMailer_SendRejectsInvalidInputBeforeDialing(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	dials := 0
	mailer.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials++
		return nil, errors.New("dial must not be called for invalid input")
	}
	cases := []struct {
		name    string
		to      string
		subject string
	}{
		{"to header injection", "alice@example.com\r\nBcc: evil@example.com", "code"},
		{"subject header injection", "alice@example.com", "hello\r\nBcc: evil@example.com"},
		{"empty to", "", "code"},
		{"invalid to", "not-an-address", "code"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := mailer.Send(context.Background(), tc.to, tc.subject, "body")
			if err == nil {
				t.Fatal("Send accepted invalid input")
			}
		})
	}
	if dials != 0 {
		t.Fatalf("dial was called %d time(s) for input rejected by validation", dials)
	}
	if got := len(server.delivered()); got != 0 {
		t.Fatalf("server accepted %d messages from rejected input", got)
	}
}

func TestSMTPMailer_SendWrapsServerRejections(t *testing.T) {
	t.Run("recipient rejected", func(t *testing.T) {
		server := startFakeSMTP(t, fakeSMTPOptions{rejectRecipient: true})
		mailer, err := NewSMTPMailer(SMTPConfig{Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com"})
		if err != nil || mailer == nil {
			t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
		}
		err = mailer.Send(context.Background(), "ghost@example.com", "code", "body")
		if err == nil {
			t.Fatal("Send succeeded though RCPT TO was rejected")
		}
		if !strings.Contains(err.Error(), "RCPT TO") {
			t.Fatalf("error = %v, want the RCPT TO stage named", err)
		}
	})
	t.Run("data rejected", func(t *testing.T) {
		server := startFakeSMTP(t, fakeSMTPOptions{rejectData: true})
		mailer, err := NewSMTPMailer(SMTPConfig{Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com"})
		if err != nil || mailer == nil {
			t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
		}
		err = mailer.Send(context.Background(), "alice@example.com", "code", "body")
		if err == nil {
			t.Fatal("Send succeeded though DATA was rejected")
		}
		if !strings.Contains(err.Error(), "DATA") {
			t.Fatalf("error = %v, want the DATA stage named", err)
		}
	})
}

func TestSMTPMailer_NilReceiverFailsClosed(t *testing.T) {
	var mailer *SMTPMailer
	if err := mailer.Send(context.Background(), "alice@example.com", "code", "body"); err == nil {
		t.Fatal("a nil *SMTPMailer must return an error, not panic")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	server := startFakeSMTP(t, fakeSMTPOptions{silent: true})
	m, err := NewSMTPMailer(SMTPConfig{Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com"})
	if err != nil || m == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", m, err)
	}
	if err := m.Send(ctx, "alice@example.com", "code", "body"); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled Send error = %v, want context.Canceled", err)
	}
}

func TestSMTPMailer_EncryptionNoneNeverUpgradesEvenWhenAdvertised(t *testing.T) {
	cert, roots := selfSignedSMTPCertificate(t)
	server := startFakeSMTP(t, fakeSMTPOptions{advertiseStartTLS: true, certificate: &cert})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com", Encryption: "none",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	mailer.tlsConfig = &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
	if err := mailer.Send(context.Background(), "alice@example.com", "code", "body"); err != nil {
		t.Fatalf("Send with encryption=none: %v", err)
	}
	if server.startedTLS() {
		t.Fatal("encryption=none upgraded to STARTTLS although the admin chose no encryption")
	}
	if cmds := strings.Join(server.commandLog(), "\n"); strings.Contains(cmds, "STARTTLS") {
		t.Fatalf("encryption=none sent STARTTLS:\n%s", cmds)
	}
	if len(server.delivered()) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(server.delivered()))
	}
}

func TestSMTPMailer_EncryptionStartTLSRequiresUpgradeBeforeCredentialsOrMessage(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{advertiseAuth: true})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
		Username: "mailer", Password: "s3cret-password", Encryption: "starttls",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	err = mailer.Send(context.Background(), "alice@example.com", "code", "body")
	if err == nil {
		t.Fatal("Send succeeded with encryption=starttls although the server does not advertise STARTTLS")
	}
	if got := mailmodel.StageOf(err); got != mailmodel.StageSTARTTLS {
		t.Fatalf("failed stage = %q, want %q (error: %v)", got, mailmodel.StageSTARTTLS, err)
	}
	cmds := strings.Join(server.commandLog(), "\n")
	if strings.Contains(cmds, "AUTH") || strings.Contains(cmds, "MAIL FROM") {
		t.Fatalf("credentials or message were sent before the required upgrade:\n%s", cmds)
	}
	if len(server.delivered()) != 0 {
		t.Fatalf("delivered %d messages, want 0", len(server.delivered()))
	}
}

func TestSMTPMailer_EncryptionTLSWrapsTheConnectionBeforeTheGreeting(t *testing.T) {
	cert, roots := selfSignedSMTPCertificate(t)
	server := startFakeSMTP(t, fakeSMTPOptions{implicitTLS: true, advertiseAuth: true, certificate: &cert})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com",
		Username: "mailer", Password: "s3cret-password", Encryption: "tls",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	mailer.tlsConfig = &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
	if err := mailer.Send(context.Background(), "alice@example.com", "Your code", "code: 123456"); err != nil {
		t.Fatalf("Send over implicit TLS: %v", err)
	}
	if !server.startedTLS() {
		t.Fatal("implicit TLS server did not observe a TLS connection")
	}
	cmds := strings.Join(server.commandLog(), "\n")
	if strings.Contains(cmds, "STARTTLS") {
		t.Fatalf("implicit TLS connection also sent STARTTLS:\n%s", cmds)
	}
	if want := "\x00mailer\x00s3cret-password"; len(server.delivered()) != 1 || server.delivered()[0].Auth != want {
		t.Fatalf("delivered over implicit TLS = %+v", server.delivered())
	}
}

func TestSMTPMailer_ImplicitTLSCertificateFailureIsAConnectTLSStageError(t *testing.T) {
	cert, _ := selfSignedSMTPCertificate(t)
	server := startFakeSMTP(t, fakeSMTPOptions{implicitTLS: true, certificate: &cert})
	mailer, err := NewSMTPMailer(SMTPConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com", Encryption: "tls",
	})
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
	}
	// No trust anchor injected: the self-signed certificate must be rejected.
	err = mailer.Send(context.Background(), "alice@example.com", "code", "body")
	if err == nil {
		t.Fatal("self-signed implicit TLS certificate was accepted without a trust anchor")
	}
	if got := mailmodel.StageOf(err); got != mailmodel.StageConnectTLS {
		t.Fatalf("failed stage = %q, want %q (error: %v)", got, mailmodel.StageConnectTLS, err)
	}
	if len(server.delivered()) != 0 {
		t.Fatalf("delivered %d messages over an unauthenticated TLS connection", len(server.delivered()))
	}
}

func TestSMTPMailer_FailureErrorsCarryCanonicalStages(t *testing.T) {
	cases := []struct {
		name   string
		opts   fakeSMTPOptions
		cfg    func(port int) SMTPConfig
		to     string
		ctx    func() (context.Context, context.CancelFunc)
		server bool
		want   string
	}{
		{
			name: "auth rejected",
			opts: fakeSMTPOptions{advertiseAuth: true, rejectAuth: true},
			cfg: func(port int) SMTPConfig {
				return SMTPConfig{Host: "127.0.0.1", Port: port, From: "noreply@example.com",
					Username: "mailer", Password: "wrong"}
			},
			to: "alice@example.com", want: mailmodel.StageAuth, server: true,
		},
		{
			name: "recipient rejected",
			opts: fakeSMTPOptions{rejectRecipient: true},
			cfg: func(port int) SMTPConfig {
				return SMTPConfig{Host: "127.0.0.1", Port: port, From: "noreply@example.com"}
			},
			to: "ghost@example.com", want: mailmodel.StageRcptTo, server: true,
		},
		{
			name: "data rejected",
			opts: fakeSMTPOptions{rejectData: true},
			cfg: func(port int) SMTPConfig {
				return SMTPConfig{Host: "127.0.0.1", Port: port, From: "noreply@example.com"}
			},
			to: "alice@example.com", want: mailmodel.StageData, server: true,
		},
		{
			name: "greeting deadline",
			opts: fakeSMTPOptions{silent: true},
			cfg: func(port int) SMTPConfig {
				return SMTPConfig{Host: "127.0.0.1", Port: port, From: "noreply@example.com"}
			},
			to: "alice@example.com",
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 150*time.Millisecond)
			},
			want: mailmodel.StageGreeting, server: true,
		},
		{
			name: "recipient validation",
			opts: fakeSMTPOptions{},
			cfg: func(port int) SMTPConfig {
				return SMTPConfig{Host: "127.0.0.1", Port: port, From: "noreply@example.com"}
			},
			to: "not-an-address", want: mailmodel.StageValidate, server: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := startFakeSMTP(t, tc.opts)
			mailer, err := NewSMTPMailer(tc.cfg(server.port()))
			if err != nil || mailer == nil {
				t.Fatalf("NewSMTPMailer: (%v, %v)", mailer, err)
			}
			ctx, cancel := context.Background(), context.CancelFunc(func() {})
			if tc.ctx != nil {
				ctx, cancel = tc.ctx()
			}
			defer cancel()
			err = mailer.Send(ctx, tc.to, "code", "body")
			if err == nil {
				t.Fatal("Send succeeded, want a staged failure")
			}
			if got := mailmodel.StageOf(err); got != tc.want {
				t.Fatalf("stage = %q, want %q (error: %v)", got, tc.want, err)
			}
		})
	}
}

func TestNewSMTPSender_BuildsFromPersistedShapeAndRejectsInvalidConfig(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{})
	sender, err := NewSMTPSender(mailmodel.TransportConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com", Encryption: "none",
	})
	if err != nil || sender == nil {
		t.Fatalf("NewSMTPSender: (%v, %v)", sender, err)
	}
	if err := sender.Send(context.Background(), "alice@example.com", "code", "body"); err != nil {
		t.Fatalf("send through factory-built sender: %v", err)
	}
	if len(server.delivered()) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(server.delivered()))
	}
	if _, err := NewSMTPSender(mailmodel.TransportConfig{}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty transport config error = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewSMTPSender(mailmodel.TransportConfig{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.com", Encryption: "bogus",
	}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("unknown encryption error = %v, want ErrInvalidConfig", err)
	}
}

func TestSMTPMailer_FromDisplayNameStaysInHeaderWhileEnvelopeUsesTheBareAddress(t *testing.T) {
	server := startFakeSMTP(t, fakeSMTPOptions{})
	sender, err := NewSMTPSender(mailmodel.TransportConfig{
		Host: "127.0.0.1", Port: server.port(), From: `"Ops Team" <ops@example.com>`, Encryption: "none",
	})
	if err != nil || sender == nil {
		t.Fatalf("NewSMTPSender: (%v, %v)", sender, err)
	}
	if err := sender.Send(context.Background(), "alice@example.com", "code", "body"); err != nil {
		t.Fatalf("send: %v", err)
	}
	msgs := server.delivered()
	if len(msgs) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(msgs))
	}
	if msgs[0].From != "ops@example.com" {
		t.Fatalf("envelope MAIL FROM = %q, want the bare address", msgs[0].From)
	}
	header, _, ok := strings.Cut(msgs[0].Data, "\r\n\r\n")
	if !ok {
		t.Fatalf("message has no header/body separator: %q", msgs[0].Data)
	}
	if !strings.Contains(header+"\r\n", `From: "Ops Team" <ops@example.com>`+"\r\n") {
		t.Fatalf("From header did not keep the display name:\n%s", header)
	}
}

// selfSignedSMTPCertificate creates a short-lived localhost certificate and a
// pool that trusts only it, so the STARTTLS test needs no system trust store and
// no external network.
func selfSignedSMTPCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "bashart-smtp-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}, pool
}
