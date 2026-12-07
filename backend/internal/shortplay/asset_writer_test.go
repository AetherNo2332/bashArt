package shortplay

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

// fakeAssetStore 是 AssetStore 的内存实现；duplicateOnce 模拟并发撞复合主键。
type fakeAssetStore struct {
	rows          []model.ShortplayAsset
	duplicateOnce bool
	conflict      bool
}

func (s *fakeAssetStore) ShortplayAssets(string) ([]model.ShortplayAsset, error) {
	return append([]model.ShortplayAsset(nil), s.rows...), nil
}

func (s *fakeAssetStore) ShortplayAssetsByParent(_ string, parentID int) ([]model.ShortplayAsset, error) {
	out := []model.ShortplayAsset{}
	for _, row := range s.rows {
		if row.DerivedFrom == parentID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *fakeAssetStore) ShortplayAssetByID(_ string, id int) (*model.ShortplayAsset, error) {
	for index := range s.rows {
		if s.rows[index].ID == id {
			row := s.rows[index]
			return &row, nil
		}
	}
	return nil, ErrNotFound
}

func (s *fakeAssetStore) CreateShortplayAsset(row *model.ShortplayAsset) error {
	if s.duplicateOnce {
		s.duplicateOnce = false
		return ErrAssetDuplicate
	}
	s.rows = append(s.rows, *row)
	return nil
}

func (s *fakeAssetStore) UpdateShortplayAsset(row *model.ShortplayAsset, revision int64) (bool, error) {
	if s.conflict {
		return false, nil
	}
	for index := range s.rows {
		if s.rows[index].ID == row.ID && s.rows[index].Revision == revision {
			s.rows[index] = *row
			return true, nil
		}
	}
	return false, nil
}

func newTestAssetWriter(t *testing.T, store AssetStore) *AssetWriter {
	t.Helper()
	writer, err := NewAssetWriter(AssetWriterOptions{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

func TestAssetWriterRequiresStore(t *testing.T) {
	if _, err := NewAssetWriter(AssetWriterOptions{}); err == nil {
		t.Fatal("nil store must be rejected")
	}
}

func TestAssetWriterCreateBaseAssignsNextID(t *testing.T) {
	store := &fakeAssetStore{rows: []model.ShortplayAsset{{ID: 2, Kind: AssetProp, Name: "油纸伞"}}}
	writer := newTestAssetWriter(t, store)
	summary, err := writer.Upsert("sp-1", UpsertAssetRequest{Kind: AssetCharacter, Name: "沈青禾", Voice: "清冷女声"})
	if err != nil {
		t.Fatal(err)
	}
	if summary.ID != 3 || summary.Kind != AssetCharacter || summary.Name != "沈青禾" {
		t.Fatalf("summary = %#v", summary)
	}
}

func TestAssetWriterRetriesDuplicateID(t *testing.T) {
	store := &fakeAssetStore{rows: []model.ShortplayAsset{{ID: 1, Kind: AssetProp, Name: "油纸伞"}}, duplicateOnce: true}
	writer := newTestAssetWriter(t, store)
	summary, err := writer.Upsert("sp-1", UpsertAssetRequest{Kind: AssetProp, Name: "第二把伞"})
	if err != nil {
		t.Fatal(err)
	}
	if summary.ID != 2 {
		t.Fatalf("retry id = %d, want 2", summary.ID)
	}
}

func TestAssetWriterUpdateMissingIsNotFound(t *testing.T) {
	writer := newTestAssetWriter(t, &fakeAssetStore{})
	_, err := writer.Upsert("sp-1", UpsertAssetRequest{AssetID: 7, Name: "无此行"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestAssetWriterCASConflictIsConflict(t *testing.T) {
	store := &fakeAssetStore{
		rows:     []model.ShortplayAsset{{ID: 1, Kind: AssetProp, Name: "油纸伞", Revision: 3}},
		conflict: true,
	}
	writer := newTestAssetWriter(t, store)
	_, err := writer.Upsert("sp-1", UpsertAssetRequest{AssetID: 1, Appearance: "深青油纸"})
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("want ConflictError, got %v", err)
	}
}

func TestAssetWriterDerivedInheritsParent(t *testing.T) {
	store := &fakeAssetStore{rows: []model.ShortplayAsset{{
		ID: 1, Kind: AssetCharacter, Name: "沈青禾", AliasesJSON: `["青禾"]`, Voice: "清冷女声", Revision: 1,
	}}}
	writer := newTestAssetWriter(t, store)
	summary, err := writer.Upsert("sp-1", UpsertAssetRequest{DerivedFrom: 1, VariantName: "战袍", Appearance: "红衣银甲"})
	if err != nil {
		t.Fatal(err)
	}
	if summary.ID != 2 || summary.Name != "沈青禾-战袍" || summary.Voice != "清冷女声" {
		t.Fatalf("summary = %#v", summary)
	}
	if len(summary.Aliases) != 1 || summary.Aliases[0] != "青禾" {
		t.Fatalf("aliases = %#v", summary.Aliases)
	}
}

func TestAssetWriterDerivedParentValidation(t *testing.T) {
	store := &fakeAssetStore{rows: []model.ShortplayAsset{
		{ID: 1, Kind: AssetCharacter, Name: "沈青禾", Revision: 1},
		{ID: 2, Kind: AssetProp, Name: "油纸伞", Revision: 1},
	}}
	writer := newTestAssetWriter(t, store)
	cases := map[string]UpsertAssetRequest{
		"missing parent": {DerivedFrom: 99, VariantName: "战袍"},
		"prop parent":    {DerivedFrom: 2, VariantName: "战袍"},
		"with name":      {DerivedFrom: 1, VariantName: "战袍", Name: "沈青禾-战袍"},
	}
	for label, req := range cases {
		_, err := writer.Upsert("sp-1", req)
		var invalid *ValidationError
		if !errors.As(err, &invalid) {
			t.Fatalf("%s: want ValidationError, got %v", label, err)
		}
	}
}
