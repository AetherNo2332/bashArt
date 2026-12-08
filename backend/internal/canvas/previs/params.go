package previs

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ParamSpec is one adjustable parameter of a procedural prop. The table must
// stay in sync with web/src/lib/canvas/previs/previs-prop-catalog.ts.
type ParamSpec struct {
	Key      string
	Min, Max float64
	Default  float64
	Integer  bool
	Options  []string // non-empty means enum; the first option is the default
}

// Materials is the shared wall material enum.
var Materials = []string{"plaster", "brick", "stone", "concrete", "wood"}

func NumSpec(key string, min, max, def float64, integer bool) ParamSpec {
	return ParamSpec{Key: key, Min: min, Max: max, Default: def, Integer: integer}
}

func EnumSpec(key string, options ...string) ParamSpec {
	return ParamSpec{Key: key, Options: options}
}

// PropParams is the parameter whitelist per procedural prop ID.
var PropParams = map[string][]ParamSpec{
	"building": {NumSpec("floors", 1, 80, 6, true), NumSpec("width", 4, 80, 14, false), NumSpec("depth", 4, 60, 12, false), NumSpec("floorHeight", 2.6, 6, 3.2, false),
		EnumSpec("style", "modern", "glass", "brick", "concrete", "ancient"), EnumSpec("roof", "flat", "gable", "chinese"), EnumSpec("balcony", "none", "front")},
	"tower":        {NumSpec("floors", 10, 150, 40, true), NumSpec("width", 12, 70, 28, false), NumSpec("setbacks", 0, 3, 2, true), EnumSpec("crown", "spire", "flat", "crown")},
	"chinese_hall": {NumSpec("bays", 3, 11, 5, true), NumSpec("depth", 5, 20, 9, false), NumSpec("tiers", 1, 5, 1, true)},
	"road":         {NumSpec("length", 2, 600, 40, false), NumSpec("width", 2, 60, 10, false), NumSpec("lanes", 0, 8, 2, true), NumSpec("sidewalk", 0, 10, 2.5, false), EnumSpec("surface", "asphalt", "stone", "dirt")},
	"wall":         {NumSpec("length", 0.5, 200, 8, false), NumSpec("height", 0.3, 20, 3, false), NumSpec("thickness", 0.08, 8, 0.3, false), EnumSpec("material", Materials...), EnumSpec("top", "none", "tiles", "battlement")},
	"ground_patch": {NumSpec("width", 0.5, 800, 20, false), NumSpec("depth", 0.5, 800, 20, false), EnumSpec("surface", "grass", "plaza", "stone", "sand", "water", "soil", "snow")},
	"stairs":       {NumSpec("width", 0.6, 40, 3, false), NumSpec("steps", 1, 60, 8, true), NumSpec("stepHeight", 0.08, 0.5, 0.17, false), NumSpec("stepDepth", 0.15, 1, 0.3, false), EnumSpec("material", "stone", "concrete", "wood")},
	"fence_line":   {NumSpec("length", 1, 200, 8, false), NumSpec("height", 0.4, 4, 1.1, false), EnumSpec("style", "wood", "metal", "stone")},
	"room":         {NumSpec("width", 2, 40, 6, false), NumSpec("depth", 2, 40, 5, false), NumSpec("height", 2.2, 8, 3, false), NumSpec("windows", 0, 6, 2, true), EnumSpec("door", "right", "none", "left", "back"), EnumSpec("front", "open", "closed")},
	"platform":     {NumSpec("width", 0.5, 200, 8, false), NumSpec("depth", 0.5, 200, 8, false), NumSpec("height", 0.05, 10, 0.6, false), EnumSpec("material", "stone", "concrete", "wood", "plaster")},
	"column":       {NumSpec("height", 0.5, 30, 3, false), NumSpec("radius", 0.05, 3, 0.25, false), EnumSpec("style", "round", "square", "chinese")},
}

// Footprints is the default ground footprint (meters) per catalog prop ID.
var Footprints = map[string]float64{
	"building": 14, "tower": 28, "chinese_hall": 17, "road": 40, "wall": 8, "ground_patch": 20, "stairs": 3, "fence_line": 8, "room": 6, "platform": 8, "column": 0.7,
	"tree_broadleaf": 5, "tree_pine": 3.6, "tree_willow": 5.5, "tree_cherry": 4.6, "tree_palm": 4, "bamboo": 2.4, "bush": 1.6, "hedge": 4, "grass": 0.9, "flowers": 1.2, "flower_bed": 3, "potted_plant": 0.6, "lotus_pond": 6,
	"ancient_house": 9, "ancient_shop": 8, "ancient_courtyard": 22, "tower_hall": 16, "pagoda": 9, "pavilion": 5, "city_gate": 32, "ancient_wall": 20, "paifang": 12, "stone_bridge": 14, "well": 2.4, "market_stall": 3, "lantern_pole": 0.8,
	"modern_house": 11, "villa": 10, "apartment": 18, "office_tower": 26, "skyscraper": 32, "shop_front": 10,
	"street_lamp": 1.6, "traffic_light": 3.4, "bench": 1.8, "bus_stop": 5, "fence": 4, "trash_bin": 0.6,
	"car": 4.6, "bus": 11, "ox_cart": 5.4, "bicycle": 1.8, "rock": 1.4, "boulder": 4, "hill": 40, "log": 4,
	"sofa": 2.2, "dining_table": 1.6, "chair": 0.52, "bed": 2.15, "bookshelf": 1.2, "desk": 1.4,
}

// NormalizeParams validates and completes a procedural prop's parameters.
// Unknown keys, out-of-range numbers and invalid enums are rejected; missing
// keys take the base value or the spec default. base is the current object
// parameter set (object_update merge), patch is the submitted change.
func NormalizeParams(propID string, base map[string]any, patch map[string]any) (map[string]any, error) {
	specs, ok := PropParams[propID]
	if !ok {
		if len(patch) > 0 {
			return nil, invalid(fmt.Sprintf("道具 %s 没有可调参数", propID))
		}
		return nil, nil
	}
	byKey := make(map[string]ParamSpec, len(specs))
	for _, spec := range specs {
		byKey[spec.Key] = spec
	}
	for key := range patch {
		if _, ok := byKey[key]; !ok {
			return nil, invalid(fmt.Sprintf("道具 %s 不支持参数 %s，可用：%s", propID, key, ParamKeys(propID)))
		}
	}
	result := make(map[string]any, len(specs))
	for _, spec := range specs {
		value, provided := patch[spec.Key]
		if !provided {
			value, provided = base[spec.Key]
		}
		if len(spec.Options) > 0 {
			choice, _ := value.(string)
			if !provided {
				choice = spec.Options[0]
			}
			if !containsString(spec.Options, choice) {
				return nil, invalid("参数 " + spec.Key + "不受支持")
			}
			result[spec.Key] = choice
			continue
		}
		number := spec.Default
		if provided {
			number = paramNumber(value, math.NaN())
		}
		if math.IsNaN(number) || math.IsInf(number, 0) || number < spec.Min || number > spec.Max {
			return nil, invalid("参数 " + spec.Key + "超出限制")
		}
		if spec.Integer {
			number = math.Round(number)
		}
		result[spec.Key] = number
	}
	return result, nil
}

// ParamKeys renders the accepted parameter list for error messages and the
// director catalog.
func ParamKeys(propID string) string {
	keys := make([]string, 0)
	for _, spec := range PropParams[propID] {
		if len(spec.Options) > 0 {
			keys = append(keys, spec.Key+"("+strings.Join(spec.Options, "/")+")")
		} else {
			keys = append(keys, fmt.Sprintf("%s(%g-%g)", spec.Key, spec.Min, spec.Max))
		}
	}
	return strings.Join(keys, ",")
}

// ParamsGuide lists every parameterized prop and its accepted parameters.
func ParamsGuide() map[string]string {
	ids := make([]string, 0, len(PropParams))
	for id := range PropParams {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	guide := make(map[string]string, len(ids))
	for _, id := range ids {
		guide[id] = ParamKeys(id)
	}
	return guide
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// paramNumber matches the document number projection: only JS-style numbers
// count, strings and null fall back.
func paramNumber(value any, fallback float64) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	default:
		return fallback
	}
}
