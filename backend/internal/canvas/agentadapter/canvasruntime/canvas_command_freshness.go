package canvasruntime

// Field edits depend only on the fields they overwrite. Structural commands
// retain a complete-document check until they declare a narrower read set.
// All comparisons use the initial document, so earlier writes in this command
// do not make its own later operations appear stale.
func canvasCommandVerifyStepRead(ledger *cloudAgentCanvasReadLedger, original map[string]any, revision int64, fs *canvasCommandFS, step canvasCommandStep) error {
	if step.Name == "new" {
		// IDs and title uniqueness are validated against the live document by
		// the planner; creation does not overwrite a previously read value.
		return nil
	}
	paths, fields := canvasCommandStepFieldPaths(fs, step)
	if fields {
		nodes, err := creationObjects(original["nodes"])
		if err != nil {
			return err
		}
		for _, path := range paths {
			entry, key, err := fs.ResolveFieldPath(path)
			if err != nil {
				return err
			}
			if node := nodes[entry.ID]; node != nil {
				spec := cloudAgentReadSetSpec{
					TargetNodeIDs: []string{entry.ID},
					TargetFields:  map[string][]string{entry.ID: {key}},
					EdgeScope:     cloudAgentReadSetEdgeNone,
				}
				if err := cloudAgentReadLedgerVerifySpec(ledger, original, revision, spec, "command"); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return canvasCommandVerifyStructuralRead(ledger, original, revision, fs, step)
}

func canvasCommandVerifyStructuralRead(ledger *cloudAgentCanvasReadLedger, original map[string]any, revision int64, fs *canvasCommandFS, step canvasCommandStep) error {
	if len(step.Args) == 0 {
		return canvasCommandError("command", "required", "结构操作需要节点路径")
	}
	entry, ok := fs.LookupNode(step.Args[0])
	if !ok {
		return canvasCommandError("command", "not_found", canvasCommandPathMissing(fs, step.Args[0]))
	}
	spec := cloudAgentReadSetSpec{TargetNodeIDs: []string{entry.ID}, EdgeScope: cloudAgentReadSetEdgeNone}
	switch step.Name {
	case "mv":
		spec.TargetFields = map[string][]string{entry.ID: {"title"}}
	case "rm", "dup":
		if step.Name == "rm" {
			spec.EdgeScope = cloudAgentReadSetEdgeIncident
		}
		if entry.Type == "submap" {
			spec.GlobalScope = cloudAgentReadSetGlobalIDUniqueness
			for _, child := range fs.Children(entry.ID) {
				spec.TargetNodeIDs = append(spec.TargetNodeIDs, child.ID)
			}
		}
	default:
		return cloudAgentStaleReadError("command", "本次操作尚未声明读取依赖，请先读取目标后使用受支持的写命令")
	}
	return cloudAgentReadLedgerVerifySpec(ledger, original, revision, spec, "command")
}

func canvasCommandStepFieldPaths(fs *canvasCommandFS, step canvasCommandStep) ([]string, bool) {
	paths, fields := []string{}, false
	switch step.Name {
	case "edit":
		if len(step.Args) > 0 {
			fields = true
			if step.Args[0] == "--glob" && len(step.Args) > 1 {
				for _, path := range canvasCommandFieldPaths(fs) {
					if canvasCommandGlobMatch(canvasCommandPathKey(step.Args[1]), canvasCommandPathKey(path)) {
						paths = append(paths, path)
					}
				}
			} else {
				paths = append(paths, step.Args[0])
			}
		}
	case "cat":
		if step.Redirect != "" {
			fields = true
			paths = append(paths, step.Redirect)
		}
	case "sed":
		if len(step.Args) == 3 {
			fields = true
			paths = append(paths, step.Args[2])
		}
	}
	return paths, fields
}
