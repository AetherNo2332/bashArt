package previs

func float64Ptr(value float64) *float64    { return &value }
func previsStringPtr(value string) *string { return &value }
func vec3Ptr(value []float64) *[]float64   { return &value }
