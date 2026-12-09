package canvasruntime

import "testing"

func TestCanvasCompileExpandsNewRun(t *testing.T) {
	for _, command := range []string{
		"new video --run 雨夜",
		"new video 雨夜 --run",
		"new --run video 雨夜",
	} {
		steps, err := Compile(command)
		if err != nil {
			t.Fatalf("%q: %v", command, err)
		}
		if len(steps) != 2 || steps[0].Name != "new" || steps[1].Name != "run" {
			t.Fatalf("%q expanded to %#v", command, steps)
		}
		if steps[1].Connector != "&&" || !steps[1].BindPrev || len(steps[1].Args) != 1 || steps[1].Args[0] != "@new" {
			t.Fatalf("%q run op is not bound to the new op: %#v", command, steps[1])
		}
	}
	// --run 是无值开关，不进标题。
	_, _, nodeType, title, _, err := canvasCommandNewArgs([]string{"video", "--run", "雨夜"})
	if err != nil || nodeType != "video" || title != "雨夜" {
		t.Fatalf("--run leaked into title: type=%q title=%q err=%v", nodeType, title, err)
	}
}
