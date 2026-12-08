package app

// 管道过滤段的文本口径在 internal/canvas/agentadapter；这里只做错误域转换。
import "yingce/backend/internal/canvas/agentadapter"

func canvasCommandFilterLines(name string, args []string, numbered bool, input string) (string, error) {
	out, err := agentadapter.FilterLines(name, args, numbered, input)
	return out, canvasCommandCompatError(err)
}

func canvasCommandFilterGrep(args []string, numbered bool, source, input string) (string, error) {
	out, err := agentadapter.FilterGrep(args, numbered, source, input)
	return out, canvasCommandCompatError(err)
}

func canvasCommandFilterText(name string, args []string, numbered bool, source, input string) (string, error) {
	out, err := agentadapter.FilterText(name, args, numbered, source, input)
	return out, canvasCommandCompatError(err)
}
