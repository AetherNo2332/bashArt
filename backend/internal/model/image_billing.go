package model

import (
	"encoding/json"
	"errors"
)

// ImagePricing 是图片用量计价的定义（上游 v105）。它使用所属模型的货币；
// 订单里的快照则用微积分记录。
type ImagePricing struct {
	InputPriceMicrocredits int64            `json:"inputPriceMicrocredits"`
	FreeInputImages        int64            `json:"freeInputImages"`
	OutputTiers            []ImagePriceTier `json:"outputTiers"`
}

// UnmarshalJSON 拒绝「字段缺失」。缺失的价格若被静默解析成 0，
// 写路径上就变成了明确免费——这是钱的问题，必须报错而不是兜底。
func (p *ImagePricing) UnmarshalJSON(raw []byte) error {
	type pricing ImagePricing
	var required struct {
		Input *int64 `json:"inputPriceMicrocredits"`
		Free  *int64 `json:"freeInputImages"`
		Tiers []struct {
			Max   *int64 `json:"maxPixels"`
			Price *int64 `json:"unitPriceMicrocredits"`
		} `json:"outputTiers"`
	}
	if err := json.Unmarshal(raw, &required); err != nil {
		return err
	}
	if required.Input == nil || required.Free == nil || len(required.Tiers) == 0 {
		return errors.New("图片输入价、免费张数和输出档位必须明确填写")
	}
	for _, tier := range required.Tiers {
		if tier.Max == nil || tier.Price == nil {
			return errors.New("图片输出像素上限和价格必须明确填写")
		}
	}
	return json.Unmarshal(raw, (*pricing)(p))
}

type ImagePriceTier struct {
	// MaxPixels 是包含上界；0 表示最后一档不设上限。
	MaxPixels             int64 `json:"maxPixels"`
	UnitPriceMicrocredits int64 `json:"unitPriceMicrocredits"`
}

type ImageOutputUsage struct {
	Index  int   `json:"index"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

// ImageBillingUsage 是一次图片任务的实际用量快照，用于结算与对账。
type ImageBillingUsage struct {
	InputImages int64              `json:"inputImages"`
	Outputs     []ImageOutputUsage `json:"outputs"`
	Source      string             `json:"source"`
}
