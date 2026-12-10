package mediaflow

import (
	"fmt"
	"reflect"
	"strings"
	"yingce/backend/internal/provider"
)

type InspectionProjectionFact struct {
	NodeID, Title, SHA256 string
	Stats                 provider.VisionImageStats
}

type InspectionBatchProjection interface {
	Count() int
	Fact(int) InspectionProjectionFact
	BeginBatch()
	AppendInspection(int)
}

// ProjectInspectionBatches selects the first original inspection for duplicate
// node/SHA identities; the port appends original objects without JSON codecs.
func ProjectInspectionBatches(port InspectionBatchProjection, budget provider.VisionBatchBudget) {
	if missingVisionProjection(port) {
		return
	}
	items := make([]provider.VisionBatchItem, 0, port.Count())
	first := map[string]int{}
	for index := 0; index < port.Count(); index++ {
		fact := port.Fact(index)
		key := fact.NodeID + "\x00" + fact.SHA256
		if _, exists := first[key]; !exists {
			first[key] = index
		}
		items = append(items, provider.VisionBatchItem{NodeID: fact.NodeID, SHA256: fact.SHA256, Stats: fact.Stats})
	}
	for _, batch := range provider.PlanVisionBatches(items, budget) {
		port.BeginBatch()
		for _, item := range batch {
			port.AppendInspection(first[item.NodeID+"\x00"+item.SHA256])
		}
	}
}

type VisualAnchorProjection interface {
	Count() int
	NodeID(int) string
	Signature(string) string
	Observe(string, string) string
	Apply(int, VisualAnchorObservation)
}
type VisualAnchorObservation struct {
	VisualIdentity                string
	RequiresVisualInspection      bool
	ObservationStatus, VisualNote string
}

func SyncVisualAnchor(port VisualAnchorProjection) {
	if missingVisionProjection(port) {
		return
	}
	for index := 0; index < port.Count(); index++ {
		id := port.NodeID(index)
		observation := port.Observe(id, port.Signature(id))
		if observation == "" {
			continue
		}
		port.Apply(index, VisualAnchorObservation{VisualIdentity: "inspected", ObservationStatus: "observed", VisualNote: observation})
	}
}

type InspectionBatchDescription interface {
	Count() int
	Fact(int) InspectionProjectionFact
	BeginBatch(int, string)
	AppendImage(BatchImage)
}
type BatchImage struct {
	NodeID string `json:"nodeId"`
	Title  string `json:"title"`
}

func DescribeInspectionBatch(port InspectionBatchDescription) {
	if missingVisionProjection(port) {
		return
	}
	batch := make([]BatchImage, 0, port.Count())
	for index := 0; index < port.Count(); index++ {
		fact := port.Fact(index)
		if strings.TrimSpace(fact.NodeID) == "" {
			continue
		}
		batch = append(batch, BatchImage{NodeID: fact.NodeID, Title: fact.Title})
	}
	if len(batch) > 0 {
		port.BeginBatch(len(batch), fmt.Sprintf("本批共附上 %d 张画面（见 batchImages）。若你这次请求的张数多于 %d 张，多出来的那些没有随本请求送出，需要下一步单独查看。", len(batch), len(batch)))
		for _, image := range batch {
			port.AppendImage(image)
		}
	}
}

func missingVisionProjection(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return value.IsNil()
	default:
		return false
	}
}
