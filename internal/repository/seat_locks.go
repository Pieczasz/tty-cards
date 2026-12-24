package repository

import (
	"encoding/binary"
	"fmt"
	"slices"
	"uuid"

	"gorm.io/gorm"
)

func lockPairing(tx *gorm.DB, userIDs []uuid.UUID) error {
	for _, key := range seatLockKeys(userIDs) {
		if err := lockKey(tx, key); err != nil {
			return err
		}
	}
	return nil
}

func seatLockKeys(userIDs []uuid.UUID) []int64 {
	keys := make([]int64, 0, len(userIDs))
	for _, id := range userIDs {
		keys = append(keys, seatAdvisoryKey(id))
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func lockSeat(tx *gorm.DB, id uuid.UUID) error {
	return lockKey(tx, seatAdvisoryKey(id))
}

// The two-int4 form, because golang-migrate holds the single-bigint one and Postgres keeps the two apart.
func lockKey(tx *gorm.DB, key int64) error {
	//nolint:gosec // G115: splitting an advisory key into its two halves, not an id
	hi, lo := int32(key>>32), int32(key)
	if err := tx.Exec("SELECT pg_advisory_xact_lock(?::int4, ?::int4)", hi, lo).Error; err != nil {
		return fmt.Errorf("lock seat key %d: %w", key, err)
	}
	return nil
}

// A uuid.UUID has no Valuer, so a raw one breaks wherever Postgres cannot infer the parameter type.
func seatAdvisoryKey(userID uuid.UUID) int64 {
	hi := binary.BigEndian.Uint64(userID[0:8])
	lo := binary.BigEndian.Uint64(userID[8:16])
	return int64(hi ^ lo) //nolint:gosec // G115: advisory key, not an id
}
