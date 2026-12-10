package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type StoryboardModelRequest struct {
	Mode, NodeID, SingleRowID, View string
	RowIDs, ReferenceNodeIDs        []string
}
type StoryboardRowIntent struct{ Identity, ResolvedSpecs json.RawMessage }
type StoryboardModelQuote struct {
	SelectionID        string `json:"selectionId"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Estimated          bool   `json:"estimated"`
	Available          bool   `json:"-"`
}
type StoryboardCatalog struct {
	Document   json.RawMessage
	Status     string
	ModelCount int
	Quotes     []StoryboardModelQuote
}
type StoryboardModelReader interface {
	RowIntent(rowID string) (StoryboardRowIntent, error)
	Catalog(StoryboardRowIntent) (StoryboardCatalog, error)
}
type StoryboardModelRow struct {
	RowID string `json:"rowId"`
	Group int    `json:"group,omitempty"`
	Issue string `json:"issue,omitempty"`
}
type StoryboardGroupQuote struct {
	RowCount int                  `json:"rowCount"`
	Complete bool                 `json:"complete"`
	Quotes   []StoryboardRowQuote `json:"quotes"`
}
type StoryboardRowQuote struct {
	SelectionID        string `json:"selectionId"`
	RowCount           int    `json:"rowCount"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Estimated          bool   `json:"estimated"`
}
type StoryboardModelGroup struct {
	Group         int                   `json:"group"`
	RowCount      int                   `json:"rowCount"`
	RowIDs        []string              `json:"rowIds"`
	Catalog       json.RawMessage       `json:"catalog"`
	ResolvedSpecs json.RawMessage       `json:"resolvedSpecs"`
	Quote         *StoryboardGroupQuote `json:"quote,omitempty"`
	QuoteStatus   string                `json:"quoteStatus"`
}
type StoryboardModelResult struct {
	Groups           []StoryboardModelGroup `json:"groups"`
	Rows             []StoryboardModelRow   `json:"rows"`
	TotalRows        int                    `json:"totalRows"`
	RequestedRows    int                    `json:"requestedRows"`
	ResolvedRows     int                    `json:"resolvedRows"`
	FailedRows       int                    `json:"failedRows"`
	ParsedComplete   bool                   `json:"parsedComplete"`
	SnapshotHash     string                 `json:"snapshotHash"`
	StoryboardNodeID string                 `json:"storyboardNodeId"`
}

func ValidateStoryboardModelQuery(req StoryboardModelRequest) error {
	if req.NodeID == "" || req.SingleRowID != "" || req.ReferenceNodeIDs != nil || (req.Mode != "image" && req.Mode != "video") {
		return storyboardFieldError("storyboardNodeId", "invalid_value", "多镜头查询需要分镜表、行 ID 列表及 image/video 模式，不能另传单行或引用")
	}
	if req.View == "details" {
		return storyboardFieldError("view", "mutually_exclusive", "分镜多行查询不支持详情视图；请按单行或句柄查询")
	}
	if len(req.RowIDs) < 1 || len(req.RowIDs) > 100 {
		return storyboardFieldError("storyboardRowIds", "item_count", "请选择1到100个分镜行")
	}
	seen := map[string]bool{}
	for _, id := range req.RowIDs {
		if id == "" || seen[id] {
			return storyboardFieldError("storyboardRowIds", "invalid_value", "分镜行 ID 不能为空或重复")
		}
		seen[id] = true
	}
	return nil
}
func QueryStoryboardModels(reader StoryboardModelReader, req StoryboardModelRequest, snapshotHash string) (StoryboardModelResult, error) {
	result := StoryboardModelResult{Groups: []StoryboardModelGroup{}, Rows: []StoryboardModelRow{}, TotalRows: len(req.RowIDs), RequestedRows: len(req.RowIDs), SnapshotHash: snapshotHash, StoryboardNodeID: req.NodeID}
	if err := ValidateStoryboardModelQuery(req); err != nil {
		return result, err
	}
	if missing(reader) {
		return result, ErrUnavailable
	}
	indexes := map[string]int{}
	catalogs := []StoryboardCatalog{}
	for _, rowID := range req.RowIDs {
		intent, err := reader.RowIntent(rowID)
		if err != nil {
			result.FailedRows++
			result.Rows = append(result.Rows, StoryboardModelRow{RowID: rowID, Issue: canvasruntime.CloudAgentSafeToolError(err)})
			continue
		}
		if !json.Valid(intent.Identity) {
			return result, ErrUnavailable
		}
		index, exists := indexes[string(intent.Identity)]
		if !exists {
			catalog, err := reader.Catalog(intent)
			if err != nil {
				return result, err
			}
			index = len(result.Groups)
			indexes[string(intent.Identity)] = index
			catalogs = append(catalogs, catalog)
			result.Groups = append(result.Groups, StoryboardModelGroup{Group: index + 1, RowIDs: []string{}, Catalog: catalog.Document, ResolvedSpecs: intent.ResolvedSpecs, QuoteStatus: StoryboardCatalogQuoteStatus(catalog, req.View)})
		}
		group := &result.Groups[index]
		group.RowIDs = append(group.RowIDs, rowID)
		group.RowCount = len(group.RowIDs)
		group.Quote = storyboardGroupQuote(catalogs[index], group.RowCount)
		result.Rows = append(result.Rows, StoryboardModelRow{RowID: rowID, Group: index + 1})
	}
	result.ResolvedRows = result.TotalRows - result.FailedRows
	result.ParsedComplete = result.FailedRows == 0
	return result, nil
}
func StoryboardCatalogQuoteStatus(catalog StoryboardCatalog, view string) string {
	switch {
	case len(catalog.Document) == 0:
		return "unavailable"
	case catalog.Status == "no_match":
		return "no_match"
	case view != "candidates":
		return "view_without_quotes"
	case catalog.ModelCount == 0:
		return "empty_page"
	default:
		return "priced"
	}
}
func storyboardGroupQuote(catalog StoryboardCatalog, count int) *StoryboardGroupQuote {
	if count <= 0 || catalog.ModelCount == 0 {
		return nil
	}
	result := &StoryboardGroupQuote{RowCount: count, Complete: true, Quotes: []StoryboardRowQuote{}}
	for _, quote := range catalog.Quotes {
		if !quote.Available {
			result.Complete = false
			continue
		}
		result.Quotes = append(result.Quotes, StoryboardRowQuote{SelectionID: quote.SelectionID, RowCount: count, AmountMicrocredits: quote.AmountMicrocredits * int64(count), Estimated: quote.Estimated})
	}
	if len(result.Quotes) == 0 {
		return nil
	}
	return result
}
