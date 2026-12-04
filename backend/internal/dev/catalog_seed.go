package dev

import (
	"context"

	"campus-resource-platform/backend/internal/common/catalog"
)

// SeedCatalogDevelopment inserts fictional rooms only when explicitly enabled.
// It never overwrites existing master data or happens inside a migration.
func SeedCatalogDevelopment(ctx context.Context, store catalog.Store) error {
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO d_catalog_rooms
		(id,name,area,department,capacity,status,open_hour,close_hour)
		VALUES ('room-101','自习室101','A楼','',30,'ACTIVE',8,22)
		ON DUPLICATE KEY UPDATE id=d_catalog_rooms.id`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO d_catalog_seats (id,room_id,label,outlet,active)
		VALUES ('seat-101-01','room-101','A01',1,1),('seat-101-02','room-101','A02',0,1)
		ON DUPLICATE KEY UPDATE id=d_catalog_seats.id`); err != nil {
		return err
	}
	return tx.Commit()
}
