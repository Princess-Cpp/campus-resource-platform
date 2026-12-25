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
		VALUES ('seat-101-01','room-101','A01',1,1),('seat-101-02','room-101','A02',0,1),('seat-101-03','room-101','A03',0,1),('seat-101-04','room-101','A04',1,1),('seat-101-05','room-101','A05',0,1),('seat-101-06','room-101','A06',0,1),('seat-101-07','room-101','A07',1,1),('seat-101-08','room-101','A08',0,1),('seat-101-09','room-101','A09',0,1),('seat-101-10','room-101','A10',1,1),('seat-101-11','room-101','A11',0,1),('seat-101-12','room-101','A12',0,1),('seat-101-13','room-101','A13',1,1),('seat-101-14','room-101','A14',0,1),('seat-101-15','room-101','A15',0,1),('seat-101-16','room-101','A16',1,1),('seat-101-17','room-101','A17',0,1),('seat-101-18','room-101','A18',0,1),('seat-101-19','room-101','A19',1,1),('seat-101-20','room-101','A20',0,1),('seat-101-21','room-101','A21',0,1),('seat-101-22','room-101','A22',1,1),('seat-101-23','room-101','A23',0,1),('seat-101-24','room-101','A24',0,1),('seat-101-25','room-101','A25',1,1),('seat-101-26','room-101','A26',0,1),('seat-101-27','room-101','A27',0,1),('seat-101-28','room-101','A28',1,1),('seat-101-29','room-101','A29',0,1),('seat-101-30','room-101','A30',0,1)
		ON DUPLICATE KEY UPDATE id=d_catalog_seats.id`); err != nil {
		return err
	}
	return tx.Commit()
}
