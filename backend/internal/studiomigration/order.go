package studiomigration

import (
	"sort"

	"gorm.io/gorm"
)

// 导入顺序必须尊重目标库的外键：按字母序会把子表排在父表前面。
// SQLite 默认不校验外键，所以这个问题只在真实 PostgreSQL 上暴露。

// orderByDependencies 按目标库的外键把表排成「父表先、子表后」的顺序。
// 同一层内保持字母序，保证结果确定。出现环时把剩余表按原顺序追加，
// 让导入照常尝试而不是卡死在排序上。
func orderByDependencies(target *gorm.DB, tables []TablePlan) []TablePlan {
	if len(tables) < 2 {
		return tables
	}
	graph := newDependencyGraph(tables, foreignKeyEdges(target, tables))
	if len(graph.parents) == 0 {
		return tables
	}
	return graph.order()
}

// dependencyGraph 是「子表 → 父表」的依赖图，按字母序稳定地逐层取出可导入的表。
type dependencyGraph struct {
	tables   []TablePlan
	index    map[string]int
	parents  map[string][]string
	waiting  map[string]int
	finished map[string]struct{}
}

func newDependencyGraph(tables []TablePlan, edges []fkEdge) *dependencyGraph {
	graph := &dependencyGraph{
		tables:   tables,
		index:    make(map[string]int, len(tables)),
		parents:  make(map[string][]string, len(tables)),
		waiting:  make(map[string]int, len(tables)),
		finished: make(map[string]struct{}, len(tables)),
	}
	for position, table := range tables {
		graph.index[table.Table] = position
	}
	seen := make(map[string]struct{}, len(edges))
	for _, edge := range edges {
		graph.addEdge(edge, seen)
	}
	return graph
}

// addEdge 只接受两端都在本次导入范围内的边，同一对表只计一次。
func (g *dependencyGraph) addEdge(edge fkEdge, seen map[string]struct{}) {
	if edge.child == edge.parent {
		return
	}
	if _, ok := g.index[edge.child]; !ok {
		return
	}
	if _, ok := g.index[edge.parent]; !ok {
		return
	}
	key := edge.child + "\x00" + edge.parent
	if _, duplicate := seen[key]; duplicate {
		return
	}
	seen[key] = struct{}{}
	g.parents[edge.child] = append(g.parents[edge.child], edge.parent)
	g.waiting[edge.child]++
}

// order 逐层取出「没有未完成父表」的表，同层按字母序。
// 出现环时把剩余表按原顺序追加，让导入照常尝试而不是卡死在排序上。
func (g *dependencyGraph) order() []TablePlan {
	ordered := make([]TablePlan, 0, len(g.tables))
	for len(ordered) < len(g.tables) {
		ready := g.readyNames()
		if len(ready) == 0 {
			return g.appendRemaining(ordered)
		}
		sort.Strings(ready)
		ordered = g.release(ordered, ready)
	}
	return ordered
}

func (g *dependencyGraph) readyNames() []string {
	ready := make([]string, 0, len(g.tables))
	for _, table := range g.tables {
		if _, done := g.finished[table.Table]; done {
			continue
		}
		if g.waiting[table.Table] == 0 {
			ready = append(ready, table.Table)
		}
	}
	return ready
}

// release 把这一层标记完成，并解除依赖它们的子表。
func (g *dependencyGraph) release(ordered []TablePlan, ready []string) []TablePlan {
	for _, name := range ready {
		ordered = append(ordered, g.tables[g.index[name]])
		g.finished[name] = struct{}{}
		for child, list := range g.parents {
			for _, parent := range list {
				if parent == name {
					g.waiting[child]--
				}
			}
		}
	}
	return ordered
}

func (g *dependencyGraph) appendRemaining(ordered []TablePlan) []TablePlan {
	for _, table := range g.tables {
		if _, done := g.finished[table.Table]; !done {
			ordered = append(ordered, table)
			g.finished[table.Table] = struct{}{}
		}
	}
	return ordered
}

type fkEdge struct{ child, parent string }

// foreignKeyEdges 读取目标库的外键关系。读不到时返回空集合，
// 由调用方退回原顺序（SQLite 默认不校验外键，字母序不会失败）。
func foreignKeyEdges(target *gorm.DB, tables []TablePlan) []fkEdge {
	switch target.Dialector.Name() {
	case "postgres":
		return postgresForeignKeyEdges(target)
	case "sqlite":
		return sqliteForeignKeyEdges(target, tables)
	default:
		return nil
	}
}

func postgresForeignKeyEdges(target *gorm.DB) []fkEdge {
	const query = `SELECT tc.table_name, ccu.table_name
FROM information_schema.table_constraints tc
JOIN information_schema.constraint_column_usage ccu
  ON tc.constraint_name = ccu.constraint_name AND tc.table_schema = ccu.table_schema
WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = current_schema()`
	rows, err := target.Raw(query).Rows()
	if err != nil {
		return nil
	}
	defer rows.Close()
	var edges []fkEdge
	for rows.Next() {
		var edge fkEdge
		if err := rows.Scan(&edge.child, &edge.parent); err != nil {
			return edges
		}
		edges = append(edges, edge)
	}
	return edges
}

func sqliteForeignKeyEdges(target *gorm.DB, tables []TablePlan) []fkEdge {
	var edges []fkEdge
	for _, table := range tables {
		rows, err := target.Raw("PRAGMA foreign_key_list(" + quoteIdentifier(target, table.Table) + ")").Rows()
		if err != nil {
			continue
		}
		columns, err := rows.Columns()
		if err != nil {
			rows.Close()
			continue
		}
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for index := range values {
				pointers[index] = &values[index]
			}
			if err := rows.Scan(pointers...); err != nil {
				continue
			}
			parent := ""
			for index, name := range columns {
				if name != "table" {
					continue
				}
				if text, ok := values[index].(string); ok {
					parent = text
				}
			}
			if parent != "" {
				edges = append(edges, fkEdge{child: table.Table, parent: parent})
			}
		}
		rows.Close()
	}
	return edges
}
