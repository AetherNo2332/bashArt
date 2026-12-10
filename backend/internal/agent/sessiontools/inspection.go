package sessiontools

type Inspection struct {
	Valid, Present, Summary, Attached, VisionTail bool
	Error                                         error
	CacheKey, NodeID, Short, Signature            string
}
type InspectionPorts struct {
	Persist func() error
	Observe func(string, bool)
	Mark    func(string, bool, string)
	Count   func(string)
}

func SettleInspection(f Inspection, p InspectionPorts) error {
	if f.Error != nil || !f.Present || !f.Valid {
		return f.Error
	}
	if p.Persist == nil || p.Observe == nil || p.Mark == nil || p.Count == nil {
		return ErrUnavailable
	}
	if f.Summary {
		if err := p.Persist(); err != nil {
			return err
		}
		p.Observe(f.NodeID+"："+f.Short, true)
	} else {
		p.Mark(f.NodeID, f.Attached && !f.VisionTail, f.Signature)
	}
	if f.CacheKey != "" {
		p.Count(f.CacheKey)
	}
	return nil
}
