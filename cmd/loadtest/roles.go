package main

type role struct {
	table *table
	host  bool
	seats int
	pace  pace
}

func (r role) plays() bool { return r.table != nil }

func planRoles(sessions int, fraction float64, seats int, p pace) []role {
	playersInWholeTables := int(float64(sessions)*fraction) / seats * seats
	roles := make([]role, sessions)
	var t *table
	seated := 0
	for i := range roles {
		if !isPlayerSlot(i, playersInWholeTables, sessions) {
			continue
		}
		opensTable := seated%seats == 0
		if opensTable {
			t = newTable()
		}
		roles[i] = role{table: t, host: opensTable, seats: seats, pace: p}
		seated++
	}
	return roles
}

func isPlayerSlot(i, players, sessions int) bool {
	return (i+1)*players/sessions != i*players/sessions
}
