package ecommerceknowledge

import (
	"encoding/json"
	"fmt"

	"yingce/backend/internal/model"
)

// BundleReceiptKey is the system setting that records the installed bundle
// digest so a process restart never re-imports the same reference data.
const BundleReceiptKey = "ecommerce_knowledge_bundle_receipt"

// BundleReport reports one bundle installation attempt.
type BundleReport struct {
	Digest           string `json:"digest"`
	AlreadyInstalled bool   `json:"alreadyInstalled"`
	SourcesInserted  int64  `json:"sourcesInserted"`
	EntriesInserted  int64  `json:"entriesInserted"`
}

// EnsureBundle initializes global reference data once per bundle version.
// Existing edits, review decisions and disabled sources win.
func (s *Service) EnsureBundle() (*BundleReport, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, fmt.Errorf("电商知识数据包服务不可用")
	}
	report := &BundleReport{Digest: Digest()}
	installed, err := bundleInstalled(s.repo, report.Digest)
	if err != nil {
		return nil, err
	}
	if installed {
		report.AlreadyInstalled = true
		return report, nil
	}
	snapshot, err := Read()
	if err != nil {
		return nil, fmt.Errorf("读取内置电商知识数据包：%w", err)
	}
	err = s.tx(func(tx Store) error {
		installed, err := bundleInstalled(tx, report.Digest)
		if err != nil {
			return err
		}
		if installed {
			report.AlreadyInstalled = true
			return nil
		}
		if report.SourcesInserted, err = tx.InsertEcommerceKnowledgeSources(snapshot.Sources); err != nil {
			return err
		}
		if report.EntriesInserted, err = tx.InsertEcommerceKnowledgeEntries(snapshot.Entries); err != nil {
			return err
		}
		receipt, err := json.Marshal(map[string]string{"digest": report.Digest})
		if err != nil {
			return err
		}
		return tx.SaveSystemSetting(&model.SystemSetting{Key: BundleReceiptKey, ValueJSON: string(receipt)})
	})
	if err != nil {
		return nil, fmt.Errorf("初始化内置电商知识数据包：%w", err)
	}
	return report, nil
}

func bundleInstalled(store Store, digest string) (bool, error) {
	setting, err := store.SystemSettingOptional(BundleReceiptKey)
	if err != nil || setting == nil {
		return false, err
	}
	var receipt struct {
		Digest string `json:"digest"`
	}
	if err := json.Unmarshal([]byte(setting.ValueJSON), &receipt); err != nil {
		return false, fmt.Errorf("电商知识数据包安装记录无效：%w", err)
	}
	return receipt.Digest == digest, nil
}
