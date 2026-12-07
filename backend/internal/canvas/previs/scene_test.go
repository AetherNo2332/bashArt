package previs

import "testing"

func TestValidateSceneLimits(t *testing.T) {
	limits := SceneLimits{Objects: 2, Cameras: 1, Lights: 1, Shots: 1}
	if err := ValidateSceneLimits(2, 1, 1, 1, limits); err != nil {
		t.Fatal(err)
	}
	for name, counts := range map[string][4]int{
		"objects":  {3, 1, 1, 1},
		"cameras":  {2, 2, 1, 1},
		"lights":   {2, 1, 2, 1},
		"shots":    {2, 1, 1, 2},
		"all over": {9, 9, 9, 9},
	} {
		if err := ValidateSceneLimits(counts[0], counts[1], counts[2], counts[3], limits); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestValidateActiveShot(t *testing.T) {
	shots := map[string]map[string]any{"shot-a": {"id": "shot-a"}}
	if err := ValidateActiveShot("shot-a", shots); err != nil {
		t.Fatal(err)
	}
	for name, active := range map[string]string{"empty": "", "unknown": "shot-b"} {
		if err := ValidateActiveShot(active, shots); err == nil {
			t.Fatalf("%s active shot accepted", name)
		}
	}
	if err := ValidateActiveShot("shot-a", nil); err == nil {
		t.Fatal("empty shot list accepted")
	}
}
