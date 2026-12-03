package app

import "fmt"

func cloudAgentReadLedgerVerifyTargets(ledger *cloudAgentCanvasReadLedger, nodes map[string]map[string]any, spec cloudAgentReadSetSpec, field string) error {
	// 目标节点：patch 是照着读到的内容写的，必须与读取时一致（呈现态已由投影排除，
	// 别人挪动位置不会连坐）。节点不存在时按「读取之后被删除」拒绝，不回落成「未变化」。
	//
	// 粒度跟着写入形态走：声明了 TargetFields 的节点只比这次 patch 覆盖的字段——同一节点上
	// 别的字段被别人改，不会覆盖掉任何东西，判成撞车只会让模型白重读一遍；没声明的
	// （media / 排版这类整节点改写）仍比整节点指纹。
	for _, id := range spec.TargetNodeIDs {
		node := nodes[id]
		if node == nil {
			return cloudAgentStaleReadError(field, fmt.Sprintf("节点 %s 在你读取之后被删除，本次未写入", id))
		}
		if keys := spec.TargetFields[id]; len(keys) > 0 {
			if err := cloudAgentReadLedgerVerifyTargetFields(ledger, node, id, keys, field); err != nil {
				return err
			}
			continue
		}
		recorded, seen := ledger.Targets[id]
		if !seen {
			return cloudAgentStaleReadError(field, fmt.Sprintf("本次要修改的节点 %s 不在你读取画布的范围内", id))
		}
		if recorded == "" {
			return cloudAgentStaleReadError(field, fmt.Sprintf("节点 %s 的生成参数在读取时就已经无效，无法确认版本", id))
		}
		current, err := cloudAgentReadSetTargetHash(node)
		if err != nil {
			return cloudAgentStaleReadError(field, fmt.Sprintf("节点 %s 的生成参数无效，无法确认版本：%s", id, err.Error()))
		}
		if current != recorded {
			return cloudAgentStaleReadError(field, fmt.Sprintf("节点 %s 的内容在你读取之后被修改过，本次未写入", id))
		}
	}
	return nil
}

func cloudAgentReadLedgerVerifyReferences(ledger *cloudAgentCanvasReadLedger, nodes map[string]map[string]any, spec cloudAgentReadSetSpec, field string) error {
	// 参考节点（连线端点）：只依赖「它存在、类型没变、生成输入与产出资源没换」，
	// 不投影节点级占用/呈现标记（如顶层 locked、position）——别人在端点节点上打标记或
	// 挪动位置，不该让本次连线失败。
	for _, id := range spec.ReferenceNodeIDs {
		recorded, seen := ledger.References[id]
		current := nodes[id]
		if !seen {
			// 读取时不存在。现在仍不存在说明「它不存在」这个事实没变——同一批 add_node
			// 新建出来的端点正落在这里（连到本批刚创建的节点，不能因为账本里没有它就拒绝）。
			if current == nil {
				continue
			}
			return cloudAgentStaleReadError(field, fmt.Sprintf("连线端点 %s 在你读取画布之后才出现，本次未写入", id))
		}
		if recorded == "" {
			return cloudAgentStaleReadError(field, fmt.Sprintf("连线端点 %s 的生成参数在读取时就已经无效，无法确认版本", id))
		}
		currentHash, err := cloudAgentReadSetReferenceHash(id, current)
		if err != nil {
			return cloudAgentStaleReadError(field, fmt.Sprintf("连线端点 %s 的生成参数无效，无法确认版本：%s", id, err.Error()))
		}
		if currentHash != recorded {
			return cloudAgentStaleReadError(field, fmt.Sprintf("连线端点 %s 在你读取之后发生了变化，本次未写入", id))
		}
	}
	return nil
}

func cloudAgentReadLedgerVerifyEdges(ledger *cloudAgentCanvasReadLedger, doc map[string]any, spec cloudAgentReadSetSpec, field string) error {
	// 端点上的连线拓扑：入边决定「什么喂给我」，出边决定「我的产出被谁接着」。
	endpoints := map[string]bool{}
	for _, id := range spec.TargetNodeIDs {
		endpoints[id] = true
	}
	for _, id := range spec.ReferenceNodeIDs {
		endpoints[id] = true
	}
	if spec.EdgeScope != cloudAgentReadSetEdgeNone {
		if ledger.Partial && !ledger.AllEdges {
			for id := range endpoints {
				if !ledger.EdgeNodeIDs[id] {
					return cloudAgentStaleReadError(field, "本次读取未包含操作端点的完整引用关系，请重新读取相关节点的引用后再修改")
				}
			}
			if spec.EdgeScope == cloudAgentReadSetEdgeAll {
				return cloudAgentStaleReadError(field, "本次读取未包含完整引用关系，请重新读取完整画布后再修改")
			}
		}
		recorded := cloudAgentReadSetEdgesFromRows(ledger.Edges, spec.EdgeScope, endpoints)
		if creationHash(recorded) != creationHash(cloudAgentReadSetEdges(doc, spec.EdgeScope, endpoints)) {
			return cloudAgentStaleReadError(field, "与本批操作端点相关的连线在你读取之后发生了变化，本次未写入")
		}
	}
	return nil
}

func cloudAgentReadLedgerVerifyGlobals(ledger *cloudAgentCanvasReadLedger, doc map[string]any, nodes map[string]map[string]any, spec cloudAgentReadSetSpec, field string) error {
	// 全局档位：整版排版（layout-all）与预演场景目录（scene-list）没有「目标/参考节点」，
	// 依赖的是画布级结构视图，只能拿记账时的整档指纹比对。
	if spec.GlobalScope != cloudAgentReadSetGlobalNone {
		label := cloudAgentReadSetGlobalLabel(spec.GlobalScope)
		recorded, seen := ledger.Globals[spec.GlobalScope]
		if !seen || recorded == "" {
			return cloudAgentStaleReadError(field, fmt.Sprintf("这次读取没有记录%s，无法确认本次修改依据的版本；%s", label, cloudAgentReadSetReadAction(spec)))
		}
		current, err := cloudAgentReadSetGlobalHash(doc, spec.GlobalScope, nodes)
		if err != nil {
			return cloudAgentStaleReadError(field, fmt.Sprintf("%s无法确认版本：%s", label, err.Error()))
		}
		if current != recorded {
			return cloudAgentStaleReadError(field, cloudAgentReadSetGlobalChangedMessage(spec.GlobalScope))
		}
	}
	return nil
}
