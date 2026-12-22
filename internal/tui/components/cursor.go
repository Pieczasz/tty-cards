package components

func StepCursor(index, delta, maxIndex int) int {
	return min(max(index+delta, 0), max(maxIndex, 0))
}

func CycleIndex(index, delta, n int) int {
	if n <= 0 {
		return 0
	}
	return ((index+delta)%n + n) % n
}
