package text

import (
	"errors"
	"strings"
	"sync"
	"time"
)

const PublisherFlushBytes = 2 << 10
const PublisherFlushInterval = 500 * time.Millisecond

type PublisherOptions struct {
	Append func(string) error
	Warn   func(error)
}

// Publisher persists deltas as an optional recovery aid. A failed append
// disables subsequent persistence without failing the upstream generation.
type Publisher struct {
	mu               sync.Mutex
	buffer           strings.Builder
	timer            *time.Timer
	disabled, closed bool
	append           func(string) error
	warn             func(error)
}

func NewPublisher(options PublisherOptions) *Publisher {
	return &Publisher{append: options.Append, warn: options.Warn}
}
func (p *Publisher) Publish(delta string) {
	if p == nil || delta == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.disabled || p.closed {
		return
	}
	p.buffer.WriteString(delta)
	if p.buffer.Len() >= PublisherFlushBytes {
		p.flushLocked()
		return
	}
	if p.timer == nil {
		p.timer = time.AfterFunc(PublisherFlushInterval, p.flush)
	}
}
func (p *Publisher) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.flushLocked()
}
func (p *Publisher) flush() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flushLocked()
}
func (p *Publisher) flushLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.disabled || p.buffer.Len() == 0 {
		return
	}
	content := p.buffer.String()
	p.buffer.Reset()
	var err error
	if p.append == nil {
		err = errors.New("text publisher append is unavailable")
	} else {
		err = p.append(content)
	}
	if err != nil {
		p.disabled = true
		if p.warn != nil {
			p.warn(err)
		}
	}
}
