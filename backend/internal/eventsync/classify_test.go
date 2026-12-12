package eventsync

import "testing"

// TestPageHasGap 固化两处既有实现的逐条语义（canvas/commands 的
// canvasEventCatchUpState 与 canvas.CanvasEventSyncLog.ReadAfter）。这些用例
// 就是"同一条规则只写一份"的回归网：任何一侧改动都必须先让这里达标。
func TestPageHasGap(t *testing.T) {
	tests := []struct {
		name        string
		after       int64
		headSeq     int64
		rowCount    int
		firstRowSeq int64
		want        bool
	}{
		{
			// 查询之后无行但权威 head 已越过游标：还有未安装进度，必须 reset。
			name: "zero rows but head beyond cursor", after: 3, headSeq: 5, rowCount: 0, firstRowSeq: 0, want: true,
		},
		{
			// 零行且 head 正好等于游标：已到权威水位，连续（零行≠缺行）。
			name: "zero rows and head equals cursor", after: 5, headSeq: 5, rowCount: 0, firstRowSeq: 0, want: false,
		},
		{
			// 零行且游标已越过 head（异常输入）：既有两处实现都判非缺口，
			// 因为零行分支只比较 headSeq > after，不回退判缺口。
			name: "zero rows and cursor beyond head stays non gap", after: 7, headSeq: 5, rowCount: 0, firstRowSeq: 0, want: false,
		},
		{
			// 空链冷启动：head 与游标同为 0，无可回放也无未安装进度。
			name: "empty chain cold start", after: 0, headSeq: 0, rowCount: 0, firstRowSeq: 0, want: false,
		},
		{
			name: "first row is exactly after plus one", after: 3, headSeq: 9, rowCount: 2, firstRowSeq: 4, want: false,
		},
		{
			name: "first row skips one sequence", after: 3, headSeq: 9, rowCount: 2, firstRowSeq: 5, want: true,
		},
		{
			// 冷启动 + 链从 1 开始：连续。
			name: "cold start from sequence one", after: 0, headSeq: 4, rowCount: 3, firstRowSeq: 1, want: false,
		},
		{
			// 冷启动但链首行不是 1：起点就缺行，必须 reset。
			name: "cold start with missing prefix", after: 0, headSeq: 4, rowCount: 2, firstRowSeq: 2, want: true,
		},
		{
			// 有行时 head 小于游标也不影响判定：比较对象是首行，不比较 head。
			name: "rows present ignore head below cursor", after: 6, headSeq: 2, rowCount: 1, firstRowSeq: 7, want: false,
		},
		{
			// 已知盲区（V-3 结案时登记）：本函数只看首行，因此"页内中段缺行"
			// 无法被发现。after=4、存活行 5,7,8（缺 6）时 firstRowSeq=5 满足
			// after+1，判为连续——seq 6 被静默跳过。
			// 当前零清理下不可达（事件链只追加不删）；但若将来引入按 created_at
			// 的中段清理，必须先升级本函数（增加行数/连续性校验），否则会漏报。
			name: "middle hole inside page is not detected", after: 4, headSeq: 8, rowCount: 3, firstRowSeq: 5, want: false,
		},
		{
			// 前缀清理（删最旧 N 行）则安全：新首行必然越过 after+1，正确报缺口。
			// 这两个用例一起把"只做前缀清理才安全"钉成可回归的契约。
			name: "prefix pruning still reports gap", after: 4, headSeq: 20, rowCount: 3, firstRowSeq: 12, want: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := PageHasGap(test.after, test.headSeq, test.rowCount, test.firstRowSeq)
			if got != test.want {
				t.Fatalf("PageHasGap(after=%d, head=%d, rows=%d, first=%d) = %v, want %v",
					test.after, test.headSeq, test.rowCount, test.firstRowSeq, got, test.want)
			}
		})
	}
}
