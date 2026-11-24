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
	edges := foreignKeyEdges(target, tables)
	if len(edges) == 0 {
		return tables
	}
	present := make(map[string]int, len(tables))
	for index, table := range tables {
		present[table.Table] = index
	}
	parents := make(map[string][]string, len(tables))
	indegree := make(map[string]int, len(tables))
	for _, table := range tables {
		indegree[table.Table] = 0
	}
	seen := make(map[string]struct{}, len(edges))
	for _, edge := range edges {
		if edge.child == edge.parent {
			continue
		}
		if _, ok := present[edge.child]; !ok {
			continue
		}
		if _, ok := present[edge.parent]; !ok {
			continue
		}
		key := edge.child + "\x00" + edge.parent
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		parents[edge.child] = append(parents[edge.child], edge.parent)
		indegree[edge.child]++
	}

	ordered := make([]TablePlan, 0, len(tables))
	done := make(map[string]struct{}, len(tables))
	for len(ordered) < len(tables) {
		ready := make([]string, 0, len(tables))
		for _, table := range tables {
			if _, finished := done[table.Table]; finished {
				continue
			}
			if indegree[table.Table] != 0 {
				continue
			}
			ready = append(ready, table.Table)
		}
		if len(ready) == 0 {
			// 环：按原顺序收尾，不阻塞导入。
			for _, table := range tables {
				if _, finished := done[table.Table]; !finished {
					ordered = append(ordered, table)
					done[table.Table] = struct{}{}
				}
			}
			break
		}
		sort.Strings(ready)
		for _, name := range ready {
			ordered = append(ordered, tables[present[name]])
			done[name] = struct{}{}
			for child, list := range parents {
				for _, parent := range list {
					if parent != name {
						continue
					}
					indegree[child]--
				}
			}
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
