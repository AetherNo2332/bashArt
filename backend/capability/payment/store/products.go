package store

// Administrator product writes. The store owns the topup_products table and
// the conditional writes; the capability owns validation and the governance
// audit callback that runs inside the same transaction.

import (
	"context"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/store/internal/query"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Create stores a new product with the caller-supplied identity. The optional
// then callback runs inside the same transaction as the insert.
func (s *S) CreateProduct(ctx context.Context, product api.Product, then func(tx.Tx) error) (api.Product, error) {
	credited, err := productMoney(product)
	if err != nil {
		return api.Product{}, err
	}
	err = s.db.Atomic(ctx, func(tx tx.Tx) error {
		_, execErr := tx.Exec(ctx, s.sql(insertProductAdminSQL),
			product.ID, product.Name, credited, product.PriceCents, product.Currency,
			product.Stock, sqldb.BoolArg(product.Active, sqldb.DialectOf(tx)),
			product.Kind, product.DurationMode, product.StorageBytes, product.StorageDays, product.PerUserLimit,
			sqldb.TimeText(s.now()), sqldb.TimeText(s.now()))
		if execErr != nil {
			return execErr
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.Product{}, err
	}
	return product, nil
}

// Update replaces an existing product by id. A missing id is ErrNotFound. The
// governance callback rides the same transaction as the conditional update.
func (s *S) UpdateProduct(ctx context.Context, product api.Product, then func(tx.Tx) error) (api.Product, error) {
	credited, err := productMoney(product)
	if err != nil {
		return api.Product{}, err
	}
	var affected int64
	err = s.db.Atomic(ctx, func(tx tx.Tx) error {
		result, execErr := tx.Exec(ctx, s.sql(updateProductAdminSQL),
			product.Name, credited, product.PriceCents, product.Currency,
			product.Stock, sqldb.BoolArg(product.Active, sqldb.DialectOf(tx)),
			product.Kind, product.DurationMode, product.StorageBytes, product.StorageDays, product.PerUserLimit,
			sqldb.TimeText(s.now()), product.ID)
		if execErr != nil {
			return execErr
		}
		affected = result
		if affected == 0 {
			return nil
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.Product{}, err
	}
	if affected == 0 {
		return api.Product{}, api.ErrNotFound
	}
	return product, nil
}

// SetActive flips only the product's active flag. A missing id is ErrNotFound.
// The stored row is read back inside the transaction so the returned Product
// carries the real persisted state.
func (s *S) ActivateProduct(ctx context.Context, id string, active bool, then func(tx.Tx) error) (api.Product, error) {
	var stored api.Product
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		affected, execErr := tx.Exec(ctx, s.sql(setProductActiveSQL),
			sqldb.BoolArg(active, sqldb.DialectOf(tx)), sqldb.TimeText(s.now()), id)
		if execErr != nil {
			return execErr
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if then != nil {
			if err := then(tx); err != nil {
				return err
			}
		}
		rows, queryErr := tx.Query(ctx, s.sql(selectProductSQL), id)
		if queryErr != nil {
			return queryErr
		}
		stored, queryErr = scanProductRow(rows)
		return queryErr
	})
	if err != nil {
		return api.Product{}, err
	}
	return stored, nil
}

// productMoney encodes the microcredit value for the product's BIGINT column.
func productMoney(product api.Product) (int64, error) {
	return query.Money(product.Microcredits)
}

// scanProduct decodes the product column list on an open cursor without
// closing it, so the single-product read and the paged list share one scan.
func scanProduct(rows tx.Rows) (api.Product, error) {
	var (
		product  api.Product
		credited int64
		active   bool
	)
	if err := rows.Scan(&product.ID, &product.Name, &credited, &product.PriceCents,
		&product.Currency, &product.Stock, &active,
		&product.Kind, &product.DurationMode, &product.StorageBytes, &product.StorageDays, &product.PerUserLimit); err != nil {
		return api.Product{}, err
	}
	product.Microcredits = query.FromInt64(credited)
	product.Active = active
	return product, nil
}

// scanProductRow decodes the product column list on an open cursor and closes
// it, so SetActive can reuse the same scan shape as Product.
func scanProductRow(rows tx.Rows) (api.Product, error) {
	defer rows.Close()
	if !rows.Next() {
		return api.Product{}, rows.Err()
	}
	return scanProduct(rows)
}

const (
	insertProductAdminSQL = `INSERT INTO topup_products
	(id, name, amount_microcredits, price_cents, currency, stock, active,
	 kind, duration_mode, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateProductAdminSQL = `UPDATE topup_products SET
	name = ?, amount_microcredits = ?, price_cents = ?, currency = ?, stock = ?, active = ?,
	kind = ?, duration_mode = ?, storage_bytes = ?, storage_days = ?, per_user_limit = ?, updated_at = ?
	WHERE id = ?`

	setProductActiveSQL = `UPDATE topup_products SET active = ?, updated_at = ? WHERE id = ?`
)
