//go:build !linux && !darwin && !windows

package systeminfo

func platformMemory() (uint64, uint64, bool)   { return 0, 0, false }
func LoadAverage() ([3]float64, bool)          { return [3]float64{}, false }
func CollectDisk(string) SystemPerformanceDisk { return SystemPerformanceDisk{} }
