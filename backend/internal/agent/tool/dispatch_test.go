package tool

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestAgentToolDispatcherFailsClosed(t *testing.T) {
	request := 1
	if err := NewDispatcher[int]("empty").Dispatch("known", request); !errors.Is(err, ErrNoConsumer) {
		t.Fatalf("empty dispatcher = %v, want ErrNoConsumer", err)
	}
	unregistered := NewDispatcher[int]("unregistered").Route("known", func(int) (bool, error) { return true, nil })
	if err := unregistered.Dispatch("unknown", request); !errors.Is(err, ErrUnregisteredTool) {
		t.Fatalf("unknown route = %v, want ErrUnregisteredTool", err)
	}
	if err := unregistered.Dispatch("", request); !errors.Is(err, ErrUnregisteredTool) {
		t.Fatalf("empty tool = %v, want ErrUnregisteredTool", err)
	}
	if err := unregistered.Dispatch("known", request); err != nil {
		t.Fatalf("known route failed: %v", err)
	}
}

func TestAgentToolDispatcherFallback(t *testing.T) {
	declined := false
	sentinel := errors.New("consumer failed")
	dispatcher := NewDispatcher[int]("test").
		Route("declines", func(int) (bool, error) { return false, nil }).
		Route("fails", func(int) (bool, error) { return true, sentinel }).
		Fallback(func(int) (bool, error) { declined = true; return true, nil })
	if err := dispatcher.Dispatch("declines", 1); err != nil || !declined {
		t.Fatalf("decline should reach fallback: err=%v declined=%v", err, declined)
	}
	if err := dispatcher.Dispatch("fails", 2); !errors.Is(err, sentinel) {
		t.Fatalf("routed error = %v", err)
	}
	closed := NewDispatcher[int]("closed").Fallback(func(int) (bool, error) { return false, nil })
	if err := closed.Dispatch("anything", 1); !errors.Is(err, ErrNoConsumer) {
		t.Fatalf("declined fallback = %v, want ErrNoConsumer", err)
	}
}

func TestAgentToolTextNormalizesLineEndings(t *testing.T) {
	const markdown = "# Tools\n\n## first\nFirst line.\nSecond line.\n\nFinal paragraph.\n\n## second\nOther description.\n"
	want := map[string]string{
		"first":  "First line.\nSecond line.\n\nFinal paragraph.",
		"second": "Other description.",
	}
	for name, input := range map[string]string{
		"lf":    markdown,
		"crlf":  strings.ReplaceAll(markdown, "\n", "\r\n"),
		"mixed": strings.Replace(markdown, "First line.\n", "First line.\r\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got := ParseText(input); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}
