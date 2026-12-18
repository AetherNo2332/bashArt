package main

import (
	"go/ast"
	"strings"
)

const (
	ruleNoPolling = "G8"

	detailTimerPolling = "time.%s in %q: ticking-timer polling is banned in capability/ and modules/ — state and progress changes are published and subscribed through eventbus (SSE), never pulled on a timer; only the declared upstream-provider polling owner capability/generation/polling/ is on the roster"
)

// pollingTimerRoster lists the module-relative directory prefixes allowed to
// drive a time-based loop. capability/generation/polling is the single owner
// of upstream provider status polling (docs/greenfield/04-slice2-w1bc-spec.md
// §1.4 "轮询状态机 polling/"); every other capability or domain publishes and
// consumes progress through eventbus instead of polling.
func pollingTimerRoster() []string {
	return []string{"capability/generation/polling/"}
}

// pollingTimerCalls are the stdlib time calls that create polling loops or
// delayed retry loops outside the single polling owner.
var pollingTimerCalls = map[string]bool{
	"NewTicker": true,
	"Tick":      true,
	"After":     true,
	"NewTimer":  true,
	"AfterFunc": true,
}

// g8NoPolling bans time-based polling loops in capability/ and modules/
// production files. Out of scope by design:
//   - foundation/ holds pure primitives (foundation/clock mirrors time.After);
//   - assembly/ owns process-level maintenance scheduling (assembly/maintenance.go);
//   - migrations/ owns its own retry backoff;
//   - *_test.go files use time.After as a test deadline.
func g8NoPolling(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		class := ClassOf(pkg.Rel)
		if class != ClassCapability && class != ClassModules {
			continue
		}
		if inPollingRoster(pkg.Rel) {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.IsTest {
				continue
			}
			forEachCall(sf, func(call *ast.CallExpr, importPath, name string, chained bool) {
				if importPath != "time" || !pollingTimerCalls[name] {
					return
				}
				out = append(out, Finding{
					Rule:   ruleNoPolling,
					Path:   sf.Rel,
					Line:   sf.Fset.Position(call.Pos()).Line,
					Detail: fmtStr(detailTimerPolling, name, pkg.Rel),
				})
			})
		}
	}
	return out
}

func inPollingRoster(dir string) bool {
	for _, prefix := range pollingTimerRoster() {
		if strings.HasPrefix(dir+"/", prefix) {
			return true
		}
	}
	return false
}