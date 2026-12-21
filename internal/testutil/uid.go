// Package testutil holds the fixtures tests share: stable ids, seats and, under the integration tag, a migrated Postgres.
package testutil

import (
	"encoding/binary"

	"uuid"
)

func UID[T ~byte | ~uint | ~uint64 | ~int](n T) uuid.UUID {
	var id uuid.UUID
	binary.BigEndian.PutUint64(id[8:], uint64(n))
	return id
}

func SeatID[T ~byte | ~uint | ~uint64 | ~int](n T) string {
	return UID(n).String()
}
