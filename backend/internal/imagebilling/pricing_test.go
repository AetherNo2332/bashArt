package imagebilling

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func officialPricing() *model.ImagePricing {
	return &model.ImagePricing{
		InputPriceMicrocredits: 50_000,
		OutputTiers: []model.ImagePriceTier{
			{MaxPixels: 2_610_000, UnitPriceMicrocredits: 130_000},
			{MaxPixels: 4_630_000, UnitPriceMicrocredits: 230_000},
		},
	}
}

func TestImageBillingPixelBoundaryAndMixedOutputs(t *testing.T) {
	for _, testCase := range []struct {
		name                string
		width, height, want int64
	}{
		{"低于边界", 1740, 1499, 180_000},
		{"正好在边界", 1740, 1500, 180_000},
		{"超过边界", 1740, 1501, 280_000},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			usage := &model.ImageBillingUsage{
				InputImages: 1,
				Outputs:     []model.ImageOutputUsage{{Width: testCase.width, Height: testCase.height}},
			}
			amount, err := Amount(officialPricing(), usage, 10_000)
			if err != nil || amount != testCase.want {
				t.Fatalf("amount=%d err=%v want=%d", amount, err, testCase.want)
			}
		})
	}

	// 混合输出：两张 2048² 落在高档、三张 1024² 落在低档。
	usage := &model.ImageBillingUsage{
		InputImages: 1,
		Outputs: []model.ImageOutputUsage{
			{Index: 0, Width: 2048, Height: 2048},
			{Index: 1, Width: 2048, Height: 2048},
			{Index: 2, Width: 1024, Height: 1024},
			{Index: 3, Width: 1024, Height: 1024},
			{Index: 4, Width: 1024, Height: 1024},
		},
	}
	amount, err := Amount(officialPricing(), usage, 10_000)
	if err != nil || amount != 900_000 {
		t.Fatalf("mixed amount=%d err=%v", amount, err)
	}

	// 预留必须覆盖最高档位：1 张输入 + 10 张输出 × 230000。
	hold, err := Reserve(officialPricing(), 1, 10, 10_000)
	if err != nil || hold != 2_350_000 {
		t.Fatalf("hold=%d err=%v", hold, err)
	}
}

func TestImageBillingRejectsMissingDimensionsAndOverlappingRules(t *testing.T) {
	if _, err := Amount(officialPricing(), &model.ImageBillingUsage{
		Outputs: []model.ImageOutputUsage{{}},
	}, 10_000); err == nil {
		t.Fatal("缺少尺寸被接受")
	}
	if _, err := Amount(officialPricing(), &model.ImageBillingUsage{
		Outputs: []model.ImageOutputUsage{{Width: 4096, Height: 4096}},
	}, 10_000); err == nil {
		t.Fatal("超出像素范围的输出被接受")
	}
	overlapping := officialPricing()
	overlapping.OutputTiers[1].MaxPixels = overlapping.OutputTiers[0].MaxPixels
	if Validate(overlapping) == nil {
		t.Fatal("重复像素边界被接受")
	}
	if _, err := Reserve(officialPricing(), -1, 1, 10_000); err == nil {
		t.Fatal("负数张数被接受")
	}
	if _, err := Reserve(officialPricing(), 1, 129, 10_000); err == nil {
		t.Fatal("超过上限的张数被接受")
	}
}

func TestImageBillingFlatPriceFreeInputsAndSingleRounding(t *testing.T) {
	// 单价 1、免费 1 张输入：2 张输入只收 1 份，2 张输出收 2 份，合计 3。
	// 乘 3333/10000 后向上取整一次 = 1，证明只在最后舍入一次而不是逐项舍入。
	flat := &model.ImagePricing{
		InputPriceMicrocredits: 1, FreeInputImages: 1,
		OutputTiers: []model.ImagePriceTier{{UnitPriceMicrocredits: 1}},
	}
	amount, err := Amount(flat, &model.ImageBillingUsage{
		InputImages: 2,
		Outputs:     []model.ImageOutputUsage{{Index: 0}, {Index: 1}},
	}, 3333)
	if err != nil || amount != 1 {
		t.Fatalf("round once amount=%d err=%v", amount, err)
	}

	// MapPrices 返回副本，不能改到原始定义。
	original := officialPricing()
	converted, err := MapPrices(original, func(v int64) (int64, error) { return v * 2, nil })
	if err != nil {
		t.Fatal(err)
	}
	if converted.InputPriceMicrocredits != 100_000 ||
		converted.OutputTiers[0].UnitPriceMicrocredits != 260_000 ||
		original.OutputTiers[0].UnitPriceMicrocredits != 130_000 {
		t.Fatalf("conversion=%#v err=%v", converted, err)
	}
}

func TestImageBillingMissingPriceIsNotFree(t *testing.T) {
	var pricing model.ImagePricing
	// 缺失 inputPriceMicrocredits 不能被解析成 0（等于免费）。
	if err := json.Unmarshal([]byte(`{"freeInputImages":0,"outputTiers":[{"maxPixels":0,"unitPriceMicrocredits":0}]}`), &pricing); err == nil {
		t.Fatal("缺失的输入价被当成了免费")
	}
	if err := json.Unmarshal([]byte(`{"inputPriceMicrocredits":0,"freeInputImages":0,"outputTiers":[{"maxPixels":0,"unitPriceMicrocredits":0}]}`), &pricing); err != nil {
		t.Fatal(err)
	}
	// 显式写 0 是合法的「明确免费」。
	amount, err := Amount(&pricing, &model.ImageBillingUsage{
		Outputs: []model.ImageOutputUsage{{}},
	}, 10_000)
	if err != nil || amount != 0 {
		t.Fatalf("explicit free=%d err=%v", amount, err)
	}
}

func TestImageBillingRejectsInvalidMultiplier(t *testing.T) {
	usage := &model.ImageBillingUsage{Outputs: []model.ImageOutputUsage{{Width: 1024, Height: 1024}}}
	for _, multiplier := range []int64{0, -1} {
		if _, err := Amount(officialPricing(), usage, multiplier); err == nil {
			t.Fatalf("multiplier=%d 被接受", multiplier)
		}
	}
}
